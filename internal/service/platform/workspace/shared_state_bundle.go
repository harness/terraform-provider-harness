package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	// sharedStateBundlePathEnvironmentVariable names the private copy of the stage bundle. The
	// Harness IaCM plugin verifies the bundle digest and exports this variable, so the provider
	// never needs the digest. The plugin-owned PLUGIN_SHARED_STATE_BUNDLE_* variables are
	// deliberately not read here.
	sharedStateBundlePathEnvironmentVariable = "HARNESS_SHARED_STATE_BUNDLE_PATH"

	// sharedStateBundleSchemaVersion is the only bundle schema version this provider understands.
	sharedStateBundleSchemaVersion = 1

	// sharedStateBundleMaxBytes mirrors the 64 MiB limit the plugin enforces on bundle files.
	sharedStateBundleMaxBytes = 64 << 20
)

const (
	sharedStateProducerAvailable   = "AVAILABLE"
	sharedStateProducerUnavailable = "UNAVAILABLE"

	sharedStateReasonSharingPaused      = "SHARING_PAUSED"
	sharedStateReasonProducerApplying   = "PRODUCER_APPLYING"
	sharedStateReasonNoOutputProjection = "NO_OUTPUT_PROJECTION"
	sharedStateOmittedSensitivePruned   = "SENSITIVE_PRUNED"
)

// sharedStateBundle holds the parts of the stage bundle (stage-bundle.schema.json) the provider
// reads. Unknown fields are ignored so additive bundle changes do not break older providers; only
// a new schema_version does.
type sharedStateBundle struct {
	SchemaVersion int                   `json:"schema_version"`
	Producers     []sharedStateProducer `json:"producers"`
}

type sharedStateProducer struct {
	Org               string                       `json:"org"`
	Project           string                       `json:"project"`
	Workspace         string                       `json:"workspace"`
	Status            string                       `json:"status"`
	UnavailableReason string                       `json:"unavailable_reason"`
	Outputs           map[string]sharedStateOutput `json:"outputs"`
}

type sharedStateOutput struct {
	Type         json.RawMessage `json:"type"`
	Value        json.RawMessage `json:"value"`
	Sensitive    bool            `json:"sensitive"`
	ValueOmitted string          `json:"value_omitted"`
}

// sharedOutputsResult carries the producer outputs split by sensitivity. Each value is a
// Terraform object keyed by output name.
type sharedOutputsResult struct {
	Outputs          tftypes.Value
	SensitiveOutputs tftypes.Value
}

// loadSharedStateBundle reads and decodes the bundle at path. Errors never include bundle
// content, because the bundle can carry sensitive output values.
func loadSharedStateBundle(path string) (*sharedStateBundle, diag.Diagnostics) {
	contents, err := readSharedStateBundleFile(path)
	if err != nil {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Unable to read the shared state bundle",
			fmt.Sprintf("Could not read the file named by %s: %s.", sharedStateBundlePathEnvironmentVariable, err),
		)}
	}

	var header struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(contents, &header); err != nil {
		return nil, malformedBundleDiagnostics(err)
	}
	if header.SchemaVersion == nil {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Malformed shared state bundle",
			"The bundle has no schema_version.",
		)}
	}
	if *header.SchemaVersion != sharedStateBundleSchemaVersion {
		return nil, diag.Diagnostics{diag.NewErrorDiagnostic(
			"Unsupported shared state bundle version",
			fmt.Sprintf(
				"The bundle has schema_version %d but this provider supports version %d. Use a Harness plugin and provider release that match.",
				*header.SchemaVersion, sharedStateBundleSchemaVersion,
			),
		)}
	}

	var bundle sharedStateBundle
	if err := json.Unmarshal(contents, &bundle); err != nil {
		return nil, malformedBundleDiagnostics(err)
	}
	return &bundle, nil
}

func readSharedStateBundleFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, unwrapPathError(err)
	}
	defer func() { _ = file.Close() }()

	contents, err := io.ReadAll(io.LimitReader(file, sharedStateBundleMaxBytes+1))
	if err != nil {
		return nil, unwrapPathError(err)
	}
	if len(contents) > sharedStateBundleMaxBytes {
		return nil, fmt.Errorf("the file is larger than %d bytes", sharedStateBundleMaxBytes)
	}
	return contents, nil
}

func unwrapPathError(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// malformedBundleDiagnostics describes a decode failure without echoing any input bytes.
func malformedBundleDiagnostics(err error) diag.Diagnostics {
	detail := "The bundle is not valid JSON of the expected shape."
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntaxErr):
		detail = fmt.Sprintf("The bundle is not valid JSON (syntax error at byte offset %d).", syntaxErr.Offset)
	case errors.As(err, &typeErr):
		detail = fmt.Sprintf("The bundle field %q has the wrong JSON type (expected %s).", typeErr.Field, typeErr.Type)
	}
	return diag.Diagnostics{diag.NewErrorDiagnostic("Malformed shared state bundle", detail)}
}

// resolveSharedOutputs finds the producer and returns its outputs. When outputNames is nil every
// output that carries a value is returned; otherwise exactly the named outputs are returned and a
// missing or value-less one is an error.
func resolveSharedOutputs(
	bundle *sharedStateBundle,
	org, project, workspace string,
	outputNames []string,
) (sharedOutputsResult, diag.Diagnostics) {
	var diags diag.Diagnostics
	reference := fmt.Sprintf("%s/%s/%s", org, project, workspace)

	producer := findSharedStateProducer(bundle, org, project, workspace)
	if producer == nil {
		diags.AddError(
			"Workspace is not shared with this workspace",
			fmt.Sprintf(
				"Workspace %q is not in the shared state bundle for this stage. It does not exist, or no active sharing grant "+
					"allows this workspace to read its outputs. Check the org_id, project_id and identifier, and the "+
					"producer's sharing grants.",
				reference,
			),
		)
		return sharedOutputsResult{}, diags
	}

	switch producer.Status {
	case sharedStateProducerAvailable:
	case sharedStateProducerUnavailable:
		diags.AddError(
			"Shared workspace outputs are unavailable",
			fmt.Sprintf("Workspace %q cannot supply outputs right now. %s", reference, describeUnavailableReason(producer.UnavailableReason)),
		)
		return sharedOutputsResult{}, diags
	default:
		diags.AddError(
			"Malformed shared state bundle",
			fmt.Sprintf("Workspace %q has an unrecognized status.", reference),
		)
		return sharedOutputsResult{}, diags
	}

	selected := outputNames
	if selected == nil {
		selected = make([]string, 0, len(producer.Outputs))
		for name, output := range producer.Outputs {
			// An output without a value was withheld by the producer. Without an explicit request
			// there is nothing to return for it, and naming it in output_names gives a specific error.
			if output.ValueOmitted == "" {
				selected = append(selected, name)
			}
		}
	}
	sort.Strings(selected)

	plain := newOutputAccumulator()
	sensitive := newOutputAccumulator()
	for _, name := range selected {
		output, ok := producer.Outputs[name]
		if !ok {
			diags.AddError(
				"Shared output not found",
				fmt.Sprintf(
					"Workspace %q is shared with this workspace but has no output named %q. Available outputs: %s.",
					reference, name, listOutputNames(producer.Outputs),
				),
			)
			continue
		}
		if output.ValueOmitted != "" {
			diags.AddError("Shared output value was not shared", describeOmittedOutput(reference, name, output.ValueOmitted))
			continue
		}

		outputType, outputValue, err := decodeSharedOutput(output)
		if err != nil {
			diags.AddError(
				"Malformed shared output",
				fmt.Sprintf("Output %q of workspace %q could not be decoded: %s.", name, reference, err),
			)
			continue
		}
		if output.Sensitive {
			sensitive.add(name, outputType, outputValue)
		} else {
			plain.add(name, outputType, outputValue)
		}
	}
	if diags.HasError() {
		return sharedOutputsResult{}, diags
	}

	return sharedOutputsResult{Outputs: plain.object(), SensitiveOutputs: sensitive.object()}, diags
}

func findSharedStateProducer(bundle *sharedStateBundle, org, project, workspace string) *sharedStateProducer {
	for index := range bundle.Producers {
		producer := &bundle.Producers[index]
		if producer.Org == org && producer.Project == project && producer.Workspace == workspace {
			return producer
		}
	}
	return nil
}

func describeUnavailableReason(reason string) string {
	switch reason {
	case sharedStateReasonSharingPaused:
		return "Reason: SHARING_PAUSED. Sharing is turned off on the producer workspace; turn it back on to share its outputs."
	case sharedStateReasonProducerApplying:
		return "Reason: PRODUCER_APPLYING. The producer workspace is applying; run this stage again after the apply finishes."
	case sharedStateReasonNoOutputProjection:
		return "Reason: NO_OUTPUT_PROJECTION. The producer workspace has not completed a successful apply since sharing became " +
			"available; apply it once to publish its outputs."
	case "":
		return "The bundle gave no reason."
	default:
		return fmt.Sprintf("Reason: %s.", reason)
	}
}

func describeOmittedOutput(reference, name, reason string) string {
	if reason == sharedStateOmittedSensitivePruned {
		return fmt.Sprintf(
			"Output %q of workspace %q is sensitive and its value was not shared (value_omitted: SENSITIVE_PRUNED): the "+
				"producer's prune-sensitive-data setting was on when the output was captured. Turn that setting off on the "+
				"producer and apply it again to share the value, or stop reading this output.",
			name, reference,
		)
	}
	return fmt.Sprintf("Output %q of workspace %q has no value (value_omitted: %s).", name, reference, reason)
}

func listOutputNames(outputs map[string]sharedStateOutput) string {
	if len(outputs) == 0 {
		return "none"
	}
	names := make([]string, 0, len(outputs))
	for name := range outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// decodeSharedOutput turns a bundle output into a Terraform value that keeps its native type.
// Errors describe the problem without echoing the value.
func decodeSharedOutput(output sharedStateOutput) (tftypes.Type, tftypes.Value, error) {
	if len(output.Type) == 0 {
		return nil, tftypes.Value{}, errors.New("it has no type")
	}
	if len(output.Value) == 0 {
		return nil, tftypes.Value{}, errors.New("it has neither a value nor value_omitted")
	}

	var rawType any
	if err := json.Unmarshal(output.Type, &rawType); err != nil {
		return nil, tftypes.Value{}, errors.New("its type is not valid JSON")
	}
	outputType, err := parseTerraformJSONType(rawType)
	if err != nil {
		return nil, tftypes.Value{}, err
	}

	value, err := tftypes.ValueFromJSONWithOpts(output.Value, outputType, tftypes.ValueFromJSONOpts{})
	if err != nil {
		// The underlying error can quote parts of the value, so it is not surfaced.
		return nil, tftypes.Value{}, fmt.Errorf("its value does not match its declared type %s", outputType)
	}
	return outputType, value, nil
}

// parseTerraformJSONType parses Terraform's JSON type syntax, for example "string",
// ["list", "string"] or ["object", {"a": "number"}].
func parseTerraformJSONType(raw any) (tftypes.Type, error) {
	switch typed := raw.(type) {
	case string:
		switch typed {
		case "string":
			return tftypes.String, nil
		case "number":
			return tftypes.Number, nil
		case "bool":
			return tftypes.Bool, nil
		case "dynamic":
			return tftypes.DynamicPseudoType, nil
		}
		return nil, fmt.Errorf("it has the unsupported type %q", typed)
	case []any:
		if len(typed) != 2 {
			return nil, errors.New("it has a malformed compound type")
		}
		kind, ok := typed[0].(string)
		if !ok {
			return nil, errors.New("it has a malformed compound type")
		}
		return parseTerraformJSONCompoundType(kind, typed[1])
	default:
		return nil, errors.New("it has a malformed type")
	}
}

func parseTerraformJSONCompoundType(kind string, raw any) (tftypes.Type, error) {
	switch kind {
	case "list", "set", "map":
		element, err := parseTerraformJSONType(raw)
		if err != nil {
			return nil, err
		}
		switch kind {
		case "list":
			return tftypes.List{ElementType: element}, nil
		case "set":
			return tftypes.Set{ElementType: element}, nil
		default:
			return tftypes.Map{ElementType: element}, nil
		}
	case "tuple":
		items, ok := raw.([]any)
		if !ok {
			return nil, errors.New("it has a malformed tuple type")
		}
		elements := make([]tftypes.Type, 0, len(items))
		for _, item := range items {
			element, err := parseTerraformJSONType(item)
			if err != nil {
				return nil, err
			}
			elements = append(elements, element)
		}
		return tftypes.Tuple{ElementTypes: elements}, nil
	case "object":
		items, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("it has a malformed object type")
		}
		attributes := make(map[string]tftypes.Type, len(items))
		for name, item := range items {
			attribute, err := parseTerraformJSONType(item)
			if err != nil {
				return nil, err
			}
			attributes[name] = attribute
		}
		return tftypes.Object{AttributeTypes: attributes}, nil
	default:
		return nil, fmt.Errorf("it has the unsupported compound type %q", kind)
	}
}

type outputAccumulator struct {
	types  map[string]tftypes.Type
	values map[string]tftypes.Value
}

func newOutputAccumulator() *outputAccumulator {
	return &outputAccumulator{types: map[string]tftypes.Type{}, values: map[string]tftypes.Value{}}
}

func (a *outputAccumulator) add(name string, outputType tftypes.Type, value tftypes.Value) {
	a.types[name] = outputType
	a.values[name] = value
}

func (a *outputAccumulator) object() tftypes.Value {
	return tftypes.NewValue(tftypes.Object{AttributeTypes: a.types}, a.values)
}

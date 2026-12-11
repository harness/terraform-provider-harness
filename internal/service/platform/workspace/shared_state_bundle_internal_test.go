package workspace

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

func TestParseTerraformJSONType(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		expected tftypes.Type
		errorMsg string
	}{
		{name: "string", raw: `"string"`, expected: tftypes.String},
		{name: "number", raw: `"number"`, expected: tftypes.Number},
		{name: "bool", raw: `"bool"`, expected: tftypes.Bool},
		{name: "dynamic", raw: `"dynamic"`, expected: tftypes.DynamicPseudoType},
		{name: "list", raw: `["list","string"]`, expected: tftypes.List{ElementType: tftypes.String}},
		{name: "set", raw: `["set","number"]`, expected: tftypes.Set{ElementType: tftypes.Number}},
		{name: "map", raw: `["map","bool"]`, expected: tftypes.Map{ElementType: tftypes.Bool}},
		{
			name:     "tuple",
			raw:      `["tuple",["string","number"]]`,
			expected: tftypes.Tuple{ElementTypes: []tftypes.Type{tftypes.String, tftypes.Number}},
		},
		{
			name:     "object",
			raw:      `["object",{"a":"string"}]`,
			expected: tftypes.Object{AttributeTypes: map[string]tftypes.Type{"a": tftypes.String}},
		},
		{name: "unsupported primitive", raw: `"integer"`, errorMsg: `unsupported type "integer"`},
		{name: "compound wrong length", raw: `["list"]`, errorMsg: "malformed compound type"},
		{name: "compound kind not a string", raw: `[1,"string"]`, errorMsg: "malformed compound type"},
		{name: "number is not a type", raw: `5`, errorMsg: "malformed type"},
		{name: "unsupported compound", raw: `["weird","string"]`, errorMsg: `unsupported compound type "weird"`},
		{name: "list with bad element", raw: `["list","integer"]`, errorMsg: "unsupported type"},
		{name: "tuple not an array", raw: `["tuple","string"]`, errorMsg: "malformed tuple type"},
		{name: "tuple with bad element", raw: `["tuple",["integer"]]`, errorMsg: "unsupported type"},
		{name: "object not a map", raw: `["object","string"]`, errorMsg: "malformed object type"},
		{name: "object with bad attribute", raw: `["object",{"a":"integer"}]`, errorMsg: "unsupported type"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var raw any
			require.NoError(t, json.Unmarshal([]byte(test.raw), &raw))

			actual, err := parseTerraformJSONType(raw)
			if test.errorMsg != "" {
				require.ErrorContains(t, err, test.errorMsg)
				return
			}
			require.NoError(t, err)
			require.True(t, test.expected.Equal(actual), "expected %s, got %s", test.expected, actual)
		})
	}
}

func TestDecodeSharedOutput(t *testing.T) {
	tests := []struct {
		name     string
		output   sharedStateOutput
		errorMsg string
	}{
		{name: "valid", output: sharedStateOutput{Type: json.RawMessage(`"string"`), Value: json.RawMessage(`"x"`)}},
		{name: "missing type", output: sharedStateOutput{Value: json.RawMessage(`"x"`)}, errorMsg: "no type"},
		{name: "missing value", output: sharedStateOutput{Type: json.RawMessage(`"string"`)}, errorMsg: "neither a value"},
		{
			name:     "type is not JSON",
			output:   sharedStateOutput{Type: json.RawMessage(`{`), Value: json.RawMessage(`"x"`)},
			errorMsg: "not valid JSON",
		},
		{
			name:     "unsupported type",
			output:   sharedStateOutput{Type: json.RawMessage(`"integer"`), Value: json.RawMessage(`1`)},
			errorMsg: "unsupported type",
		},
		{
			name:     "value does not match type",
			output:   sharedStateOutput{Type: json.RawMessage(`"number"`), Value: json.RawMessage(`"secret-text"`)},
			errorMsg: "does not match its declared type",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := decodeSharedOutput(test.output)
			if test.errorMsg == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.errorMsg)
			require.NotContains(t, err.Error(), "secret-text")
		})
	}
}

func TestDescribeUnavailableReason(t *testing.T) {
	tests := []struct {
		reason   string
		expected string
	}{
		{reason: sharedStateReasonSharingPaused, expected: "Reason: SHARING_PAUSED."},
		{reason: sharedStateReasonProducerApplying, expected: "Reason: PRODUCER_APPLYING."},
		{reason: sharedStateReasonNoOutputProjection, expected: "Reason: NO_OUTPUT_PROJECTION."},
		{reason: "", expected: "The bundle gave no reason."},
		{reason: "SOMETHING_NEW", expected: "Reason: SOMETHING_NEW."},
	}

	for _, test := range tests {
		t.Run(test.reason, func(t *testing.T) {
			require.Contains(t, describeUnavailableReason(test.reason), test.expected)
		})
	}
}

func TestDescribeOmittedOutput(t *testing.T) {
	tests := []struct {
		name     string
		reason   string
		expected string
	}{
		{name: "sensitive pruned", reason: sharedStateOmittedSensitivePruned, expected: "prune-sensitive-data"},
		{name: "other reason", reason: "TOO_LARGE", expected: "value_omitted: TOO_LARGE"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Contains(t, describeOmittedOutput("org/project/workspace", "out", test.reason), test.expected)
		})
	}
}

func TestListOutputNames(t *testing.T) {
	require.Equal(t, "none", listOutputNames(nil))
	require.Equal(t, "a, b", listOutputNames(map[string]sharedStateOutput{"b": {}, "a": {}}))
}

func TestUnwrapPathError(t *testing.T) {
	plain := errors.New("plain")
	require.Equal(t, plain, unwrapPathError(plain))
	require.Equal(t, fs.ErrNotExist, unwrapPathError(&os.PathError{Op: "open", Path: "/x", Err: fs.ErrNotExist}))
}

func TestReadSharedStateBundleFileErrors(t *testing.T) {
	directory := t.TempDir()
	oversized := filepath.Join(directory, "oversized.json")
	file, err := os.Create(oversized)
	require.NoError(t, err)
	require.NoError(t, file.Truncate(sharedStateBundleMaxBytes+1))
	require.NoError(t, file.Close())

	tests := []struct {
		name     string
		path     string
		errorMsg string
	}{
		{name: "missing file", path: filepath.Join(directory, "missing.json"), errorMsg: "no such file"},
		{name: "path is a directory", path: directory, errorMsg: "is a directory"},
		{name: "file over the size limit", path: oversized, errorMsg: "larger than"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := readSharedStateBundleFile(test.path)
			require.ErrorContains(t, err, test.errorMsg)
		})
	}
}

func TestMalformedBundleDiagnostics(t *testing.T) {
	var typeErr error
	typeErr = json.Unmarshal([]byte(`{"schema_version":1,"producers":"x"}`), &sharedStateBundle{})
	require.Error(t, typeErr)
	var syntaxErr error
	syntaxErr = json.Unmarshal([]byte(`{`), &sharedStateBundle{})
	require.Error(t, syntaxErr)

	tests := []struct {
		name     string
		err      error
		expected string
	}{
		{name: "wrong JSON type", err: typeErr, expected: "wrong JSON type"},
		{name: "syntax error", err: syntaxErr, expected: "valid JSON"},
		{name: "other error", err: errors.New("boom"), expected: "expected shape"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diagnostics := malformedBundleDiagnostics(test.err)
			require.Len(t, diagnostics, 1)
			require.Contains(t, diagnostics[0].Detail(), test.expected)
		})
	}
}

func TestResolveSharedOutputsProducerStates(t *testing.T) {
	bundle := &sharedStateBundle{Producers: []sharedStateProducer{
		{Org: "o", Project: "p", Workspace: "unknown-status", Status: "WEIRD"},
		{Org: "o", Project: "p", Workspace: "bad-output", Status: sharedStateProducerAvailable, Outputs: map[string]sharedStateOutput{
			"broken": {Type: json.RawMessage(`"integer"`), Value: json.RawMessage(`1`)},
			"gone":   {ValueOmitted: "TOO_LARGE"},
		}},
	}}

	tests := []struct {
		name        string
		workspace   string
		outputNames []string
		expected    string
	}{
		{name: "unrecognized status", workspace: "unknown-status", expected: "unrecognized status"},
		{name: "undecodable output", workspace: "bad-output", outputNames: []string{"broken"}, expected: "could not be decoded"},
		{name: "value-less output", workspace: "bad-output", outputNames: []string{"gone"}, expected: "has no value"},
		{name: "missing output", workspace: "bad-output", outputNames: []string{"nope"}, expected: "Available outputs: broken, gone"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, diagnostics := resolveSharedOutputs(bundle, "o", "p", test.workspace, test.outputNames)
			require.True(t, diagnostics.HasError())
			var text string
			for _, diagnostic := range diagnostics {
				text += diagnostic.Summary() + " " + diagnostic.Detail() + "\n"
			}
			require.Contains(t, text, test.expected)
		})
	}
}

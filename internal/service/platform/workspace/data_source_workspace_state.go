package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const workspaceStateBundleSchemaVersion = 1

type workspaceStateBundle struct {
	SchemaVersion int                               `json:"schema_version"`
	Producers     map[string]workspaceStateProducer `json:"producers"`
}

type workspaceStateProducer struct {
	Available         bool                            `json:"available"`
	UnavailableReason string                          `json:"unavailable_reason"`
	Outputs           map[string]workspaceStateOutput `json:"outputs"`
}

type workspaceStateOutput struct {
	Value json.RawMessage `json:"value"`
	Type  json.RawMessage `json:"type"`
}

func loadWorkspaceStateBundle(path, expectedDigest, workspace string) (types.Dynamic, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return types.DynamicNull(), fmt.Errorf("read shared state bundle: %w", err)
	}

	sum := sha256.Sum256(contents)
	actualDigest := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualDigest, expectedDigest) {
		return types.DynamicNull(),
			fmt.Errorf("shared state bundle digest mismatch: got %s, want %s", actualDigest, expectedDigest)
	}

	var bundle workspaceStateBundle
	if err := json.Unmarshal(contents, &bundle); err != nil {
		return types.DynamicNull(), fmt.Errorf("decode shared state bundle: %w", err)
	}
	if bundle.SchemaVersion != workspaceStateBundleSchemaVersion {
		return types.DynamicNull(),
			fmt.Errorf("unsupported shared state bundle schema version %d", bundle.SchemaVersion)
	}

	producer, ok := bundle.Producers[workspace]
	if !ok {
		return types.DynamicNull(), fmt.Errorf("producer %q is not present in the shared state bundle", workspace)
	}
	if !producer.Available {
		reason := producer.UnavailableReason
		if reason == "" {
			reason = "no reason was supplied"
		}
		return types.DynamicNull(), fmt.Errorf("producer %q is unavailable: %s", workspace, reason)
	}

	outputTypes := make(map[string]attr.Type, len(producer.Outputs))
	outputValues := make(map[string]attr.Value, len(producer.Outputs))
	for name, output := range producer.Outputs {
		value, err := terraformOutputValue(output.Value, output.Type)
		if err != nil {
			return types.DynamicNull(), fmt.Errorf("decode output %q: %w", name, err)
		}
		outputTypes[name] = value.Type(nil)
		outputValues[name] = value
	}

	outputs, diagnostics := types.ObjectValue(outputTypes, outputValues)
	if diagnostics.HasError() {
		return types.DynamicNull(), fmt.Errorf("construct workspace outputs: %v", diagnostics.Errors())
	}
	return types.DynamicValue(outputs), nil
}

func terraformOutputValue(rawValue, rawType json.RawMessage) (attr.Value, error) {
	var value any
	valueDecoder := json.NewDecoder(strings.NewReader(string(rawValue)))
	valueDecoder.UseNumber()
	if err := valueDecoder.Decode(&value); err != nil {
		return nil, err
	}

	var terraformType any
	typeDecoder := json.NewDecoder(strings.NewReader(string(rawType)))
	typeDecoder.UseNumber()
	if err := typeDecoder.Decode(&terraformType); err != nil {
		return nil, err
	}
	return terraformValue(value, terraformType)
}

func terraformValue(value, terraformType any) (attr.Value, error) {
	switch typeValue := terraformType.(type) {
	case string:
		return terraformPrimitiveValue(value, typeValue)
	case []any:
		return terraformCollectionValue(value, typeValue)
	default:
		return nil, fmt.Errorf("unsupported Terraform type %v", terraformType)
	}
}

func terraformPrimitiveValue(value any, terraformType string) (attr.Value, error) {
	switch terraformType {
	case "string":
		if value == nil {
			return types.StringNull(), nil
		}
		stringValue, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("expected string, got %T", value)
		}
		return types.StringValue(stringValue), nil
	case "bool":
		if value == nil {
			return types.BoolNull(), nil
		}
		boolValue, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("expected bool, got %T", value)
		}
		return types.BoolValue(boolValue), nil
	case "number":
		if value == nil {
			return types.NumberNull(), nil
		}
		numberValue, ok := value.(json.Number)
		if !ok {
			return nil, fmt.Errorf("expected number, got %T", value)
		}
		parsed, _, err := big.ParseFloat(numberValue.String(), 10, 512, big.ToNearestEven)
		if err != nil {
			return nil, fmt.Errorf("parse number: %w", err)
		}
		return types.NumberValue(parsed), nil
	case "dynamic":
		inferred, err := inferTerraformValue(value)
		if err != nil {
			return nil, err
		}
		if inferred.IsNull() {
			return types.DynamicNull(), nil
		}
		if inferred.IsUnknown() {
			return types.DynamicUnknown(), nil
		}
		return types.DynamicValue(inferred), nil
	default:
		return nil, fmt.Errorf("unsupported Terraform primitive type %q", terraformType)
	}
}

func terraformCollectionValue(value any, terraformType []any) (attr.Value, error) {
	if len(terraformType) != 2 {
		return nil, fmt.Errorf("invalid Terraform collection type %v", terraformType)
	}
	kind, ok := terraformType[0].(string)
	if !ok {
		return nil, fmt.Errorf("invalid Terraform collection kind %v", terraformType[0])
	}

	switch kind {
	case "list", "set":
		return terraformSequenceValue(value, terraformType[1], kind)
	case "tuple":
		return terraformTupleValue(value, terraformType[1])
	case "map":
		return terraformMapValue(value, terraformType[1])
	case "object":
		return terraformObjectValue(value, terraformType[1])
	default:
		return nil, fmt.Errorf("unsupported Terraform collection type %q", kind)
	}
}

func terraformSequenceValue(value, elementType any, kind string) (attr.Value, error) {
	if elementType == "dynamic" && value != nil {
		return inferTerraformValue(value)
	}
	elementAttrType, err := terraformAttrType(elementType)
	if err != nil {
		return nil, err
	}
	if value == nil {
		if kind == "list" {
			return types.ListNull(elementAttrType), nil
		}
		return types.SetNull(elementAttrType), nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("expected array, got %T", value)
	}
	values := make([]attr.Value, 0, len(items))
	for _, item := range items {
		converted, err := terraformValue(item, elementType)
		if err != nil {
			return nil, err
		}
		values = append(values, converted)
	}
	if kind == "list" {
		result, diagnostics := types.ListValue(elementAttrType, values)
		if diagnostics.HasError() {
			return nil, fmt.Errorf("construct list: %v", diagnostics.Errors())
		}
		return result, nil
	}
	result, diagnostics := types.SetValue(elementAttrType, values)
	if diagnostics.HasError() {
		return nil, fmt.Errorf("construct set: %v", diagnostics.Errors())
	}
	return result, nil
}

func terraformTupleValue(value, tupleType any) (attr.Value, error) {
	typeItems, ok := tupleType.([]any)
	if !ok {
		return nil, fmt.Errorf("invalid tuple type %v", tupleType)
	}
	itemTypes := make([]attr.Type, 0, len(typeItems))
	for _, itemType := range typeItems {
		convertedType, err := terraformAttrType(itemType)
		if err != nil {
			return nil, err
		}
		itemTypes = append(itemTypes, convertedType)
	}
	if value == nil {
		return types.TupleNull(itemTypes), nil
	}
	items, ok := value.([]any)
	if !ok || len(items) != len(typeItems) {
		return nil, fmt.Errorf("tuple value does not match its type")
	}
	values := make([]attr.Value, 0, len(items))
	for index, item := range items {
		converted, err := terraformValue(item, typeItems[index])
		if err != nil {
			return nil, err
		}
		values = append(values, converted)
	}
	result, diagnostics := types.TupleValue(itemTypes, values)
	if diagnostics.HasError() {
		return nil, fmt.Errorf("construct tuple: %v", diagnostics.Errors())
	}
	return result, nil
}

func terraformMapValue(value, elementType any) (attr.Value, error) {
	if elementType == "dynamic" && value != nil {
		return inferTerraformValue(value)
	}
	elementAttrType, err := terraformAttrType(elementType)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return types.MapNull(elementAttrType), nil
	}
	items, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected object, got %T", value)
	}
	values := make(map[string]attr.Value, len(items))
	for name, item := range items {
		converted, err := terraformValue(item, elementType)
		if err != nil {
			return nil, err
		}
		values[name] = converted
	}
	result, diagnostics := types.MapValue(elementAttrType, values)
	if diagnostics.HasError() {
		return nil, fmt.Errorf("construct map: %v", diagnostics.Errors())
	}
	return result, nil
}

func terraformObjectValue(value, objectType any) (attr.Value, error) {
	typeItems, ok := objectType.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid object type %v", objectType)
	}
	attributeTypes := make(map[string]attr.Type, len(typeItems))
	for name, itemType := range typeItems {
		convertedType, err := terraformAttrType(itemType)
		if err != nil {
			return nil, err
		}
		attributeTypes[name] = convertedType
	}
	if value == nil {
		return types.ObjectNull(attributeTypes), nil
	}
	items, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected object, got %T", value)
	}
	if len(items) != len(typeItems) {
		return nil, fmt.Errorf("object value keys do not match its declared type")
	}
	for name := range typeItems {
		if _, exists := items[name]; !exists {
			return nil, fmt.Errorf("object value keys do not match its declared type")
		}
	}
	values := make(map[string]attr.Value, len(typeItems))
	for name, itemType := range typeItems {
		converted, err := terraformValue(items[name], itemType)
		if err != nil {
			return nil, err
		}
		values[name] = converted
	}
	result, diagnostics := types.ObjectValue(attributeTypes, values)
	if diagnostics.HasError() {
		return nil, fmt.Errorf("construct object: %v", diagnostics.Errors())
	}
	return result, nil
}

func terraformAttrType(terraformType any) (attr.Type, error) {
	nullValue, err := terraformValue(nil, terraformType)
	if err != nil {
		return nil, err
	}
	return nullValue.Type(nil), nil
}

func inferTerraformValue(value any) (attr.Value, error) {
	switch inferred := value.(type) {
	case nil:
		return types.DynamicNull(), nil
	case string:
		return types.StringValue(inferred), nil
	case bool:
		return types.BoolValue(inferred), nil
	case json.Number:
		return terraformPrimitiveValue(inferred, "number")
	case []any:
		elementTypes := make([]attr.Type, 0, len(inferred))
		elementValues := make([]attr.Value, 0, len(inferred))
		for _, item := range inferred {
			converted, err := inferTerraformValue(item)
			if err != nil {
				return nil, err
			}
			elementTypes = append(elementTypes, converted.Type(nil))
			elementValues = append(elementValues, converted)
		}
		result, diagnostics := types.TupleValue(elementTypes, elementValues)
		if diagnostics.HasError() {
			return nil, fmt.Errorf("construct dynamic tuple: %v", diagnostics.Errors())
		}
		return result, nil
	case map[string]any:
		attributeTypes := make(map[string]attr.Type, len(inferred))
		attributeValues := make(map[string]attr.Value, len(inferred))
		for name, item := range inferred {
			converted, err := inferTerraformValue(item)
			if err != nil {
				return nil, err
			}
			attributeTypes[name] = converted.Type(nil)
			attributeValues[name] = converted
		}
		result, diagnostics := types.ObjectValue(attributeTypes, attributeValues)
		if diagnostics.HasError() {
			return nil, fmt.Errorf("construct dynamic object: %v", diagnostics.Errors())
		}
		return result, nil
	default:
		return nil, fmt.Errorf("cannot infer dynamic Terraform type from %T", value)
	}
}

package workorder

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaPath = "../../contracts/workorder/v0/workorder.schema.json"

// TestSchemaMatchesGoTypes fails when the Go struct and the published JSON
// Schema drift apart: every JSON field must exist on both sides.
func TestSchemaMatchesGoTypes(t *testing.T) {
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	var walk func(path string, typ reflect.Type, node map[string]any)
	walk = func(path string, typ reflect.Type, node map[string]any) {
		props, _ := node["properties"].(map[string]any)
		goFields := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			goFields[name] = f.Type
		}
		for name := range goFields {
			if _, ok := props[name]; !ok {
				t.Errorf("%s.%s is in Go but not in the schema", path, name)
			}
		}
		var names []string
		for name := range props {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			ft, ok := goFields[name]
			if !ok {
				t.Errorf("%s.%s is in the schema but not in Go", path, name)
				continue
			}
			child, _ := props[name].(map[string]any)
			if ft.Kind() == reflect.Struct && ft.PkgPath() == typ.PkgPath() {
				walk(path+"."+name, ft, child)
			}
		}
	}
	walk("work_order", reflect.TypeOf(WorkOrder{}), schema)
}

// TestExamplesConformToSchemaAndCharter validates every example Work Order
// against the JSON Schema and the Go charter rules.
func TestExamplesConformToSchemaAndCharter(t *testing.T) {
	c := jsonschema.NewCompiler()
	sch, err := c.Compile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir("../../examples/workorders")
	if len(files) == 0 {
		t.Fatal("no examples found")
	}
	for _, f := range files {
		t.Run(f.Name(), func(t *testing.T) {
			raw, err := os.ReadFile("../../examples/workorders/" + f.Name())
			if err != nil {
				t.Fatal(err)
			}
			inst, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			if err := sch.Validate(inst); err != nil {
				t.Fatalf("schema: %v", err)
			}
			var wo WorkOrder
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&wo); err != nil {
				t.Fatal(err)
			}
			if err := Validate(wo); err != nil {
				t.Fatalf("charter: %v", err)
			}
		})
	}
}

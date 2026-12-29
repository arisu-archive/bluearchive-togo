package golang

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/internal/schema"
)

type converterSpec struct {
	emit func(*schema.Declaration) (*emittedCode, error)
	wrap func(baseName, goType string) (string, *emittedCode, error)
	post func(*schema.Declaration) (*emittedCode, error)
}

var converterCatalog = map[schema.ConverterKind]converterSpec{
	schema.ConverterStringEnum: {
		emit: emitStringEnum,
	},
	schema.ConverterKillLogCollection: {
		emit: emitKillLogCollection,
	},
	schema.ConverterVector: {
		wrap: wrapVector,
	},
	schema.ConverterTBGHexLocation: {
		wrap: wrapTBGHexLocation,
	},
	schema.ConverterJSONString: {
		wrap: wrapJSONString,
	},
	schema.ConverterTBGEncounterDB: {
		wrap: wrapTBGEncounterDB,
		post: emitTBGEncounterDB,
	},
}

func emitStringEnum(declaration *schema.Declaration) (*emittedCode, error) {
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s string\n", declaration.Name)
	if len(declaration.EnumValues) > 0 {
		builder.WriteString("\nconst (\n")
		for _, value := range declaration.EnumValues {
			fmt.Fprintf(
				&builder,
				"\t%s_%s %s = %q\n",
				declaration.Name,
				value.Name,
				declaration.Name,
				value.Name,
			)
		}
		builder.WriteString(")\n")
	}
	return &emittedCode{code: builder.String()}, nil
}

func emitKillLogCollection(declaration *schema.Declaration) (*emittedCode, error) {
	name := declaration.Name
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s []*KillLog\n\n", name)
	fmt.Fprintf(&builder, "func (c %s) MarshalJSON() ([]byte, error) {\n", name)
	builder.WriteString("\tm := make(map[string]int32, len(c))\n")
	builder.WriteString("\tfor _, k := range c {\n")
	builder.WriteString("\t\tif k == nil || k.EntityId == nil {\n")
	builder.WriteString("\t\t\tcontinue\n")
	builder.WriteString("\t\t}\n")
	builder.WriteString("\t\tm[strconv.Itoa(int(k.EntityId.UniqueId))] = k.Frame\n")
	builder.WriteString("\t}\n")
	builder.WriteString("\tout, err := json.Marshal(m)\n")
	builder.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", name)
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn out, nil\n")
	builder.WriteString("}\n\n")
	fmt.Fprintf(&builder, "func (c *%s) UnmarshalJSON(data []byte) error {\n", name)
	builder.WriteString("\tvar m map[string]int32\n")
	builder.WriteString("\tif err := json.Unmarshal(data, &m); err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", name)
	builder.WriteString("\t}\n")
	builder.WriteString("\tout := make([]*KillLog, 0, len(m))\n")
	builder.WriteString("\tfor k, v := range m {\n")
	builder.WriteString("\t\tid, err := strconv.ParseInt(k, 10, 32)\n")
	builder.WriteString("\t\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\t\treturn fmt.Errorf(\"%s: parse key %%q: %%w\", k, err)\n", name)
	builder.WriteString("\t\t}\n")
	builder.WriteString("\t\tout = append(out, &KillLog{Frame: v, EntityId: &EntityId{UniqueId: int32(id)}})\n")
	builder.WriteString("\t}\n")
	fmt.Fprintf(&builder, "\t*c = %s(out)\n", name)
	builder.WriteString("\treturn nil\n")
	builder.WriteString("}\n")
	return &emittedCode{
		code:    builder.String(),
		imports: []string{stdImportJSON, stdImportFmt, stdImportStrconv},
	}, nil
}

func wrapVector(baseName, goType string) (string, *emittedCode, error) {
	var components []string
	switch goType {
	case unityTypeVector2:
		components = []string{"X", "Y"}
	case unityTypeVector3:
		components = []string{"X", "Y", "Z"}
	case unityTypeVector4:
		components = []string{"X", "Y", "Z", "W"}
	default:
		return "", nil, fmt.Errorf("VectorConverter: unsupported Go type %q", goType)
	}

	wrapper := baseName + "Vec"
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s %s\n\n", wrapper, goType)
	fmt.Fprintf(&builder, "func (v %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	fmt.Fprintf(&builder, "\tout, err := json.Marshal([%d]float32{", len(components))
	for i, component := range components {
		if i > 0 {
			builder.WriteString(", ")
		}
		fmt.Fprintf(&builder, "v.%s", component)
	}
	builder.WriteString("})\n")
	builder.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn out, nil\n")
	builder.WriteString("}\n\n")
	fmt.Fprintf(&builder, "func (v *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	fmt.Fprintf(&builder, "\tvar a [%d]float32\n", len(components))
	builder.WriteString("\tif err := json.Unmarshal(data, &a); err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	for i, component := range components {
		fmt.Fprintf(&builder, "\tv.%s = a[%d]\n", component, i)
	}
	builder.WriteString("\treturn nil\n")
	builder.WriteString("}\n")
	return wrapper, &emittedCode{
		code:    builder.String(),
		imports: []string{stdImportJSON, stdImportFmt},
	}, nil
}

func wrapTBGHexLocation(baseName, goType string) (string, *emittedCode, error) {
	if goType != "HexLocation" {
		return "", nil, fmt.Errorf("TBGHexLocationConverter: unsupported Go type %q", goType)
	}

	wrapper := baseName + "Hex"
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s %s\n\n", wrapper, goType)
	fmt.Fprintf(&builder, "func (v %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	builder.WriteString("\tout, err := json.Marshal(fmt.Sprintf(\"%d,%d,%d\", v.X, v.Y, v.Z))\n")
	builder.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn out, nil\n")
	builder.WriteString("}\n\n")
	fmt.Fprintf(&builder, "func (v *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	builder.WriteString("\tvar s string\n")
	builder.WriteString("\tif err := json.Unmarshal(data, &s); err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\tparts := strings.Split(s, \",\")\n")
	builder.WriteString("\tif len(parts) != 3 {\n")
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"%s: expected 3 components, got %%d in %%q\", len(parts), s)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\tdst := [3]*int32{&v.X, &v.Y, &v.Z}\n")
	builder.WriteString("\tfor i, p := range parts {\n")
	builder.WriteString("\t\tn, err := strconv.ParseInt(strings.TrimSpace(p), 10, 32)\n")
	builder.WriteString("\t\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\t\treturn fmt.Errorf(\"%s: parse component %%d: %%w\", i, err)\n", wrapper)
	builder.WriteString("\t\t}\n")
	builder.WriteString("\t\t*dst[i] = int32(n)\n")
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn nil\n")
	builder.WriteString("}\n")
	return wrapper, &emittedCode{
		code:    builder.String(),
		imports: []string{stdImportJSON, stdImportFmt, stdImportStrconv, "strings"},
	}, nil
}

func wrapJSONString(baseName, goType string) (string, *emittedCode, error) {
	wrapper := baseName + "Str"
	var builder strings.Builder
	fmt.Fprintf(&builder, "type %s %s\n\n", wrapper, goType)
	fmt.Fprintf(&builder, "func (v %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	fmt.Fprintf(&builder, "\tinner, err := json.Marshal((*%s)(&v))\n", goType)
	builder.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn nil, fmt.Errorf(\"%s marshal inner: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\tout, err := json.Marshal(string(inner))\n")
	builder.WriteString("\tif err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn nil, fmt.Errorf(\"%s marshal string: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn out, nil\n")
	builder.WriteString("}\n\n")
	fmt.Fprintf(&builder, "func (v *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	builder.WriteString("\tvar s string\n")
	builder.WriteString("\tif err := json.Unmarshal(data, &s); err != nil {\n")
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"%s unmarshal string: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	fmt.Fprintf(&builder, "\tif err := json.Unmarshal([]byte(s), (*%s)(v)); err != nil {\n", goType)
	fmt.Fprintf(&builder, "\t\treturn fmt.Errorf(\"%s unmarshal inner: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n")
	builder.WriteString("\treturn nil\n")
	builder.WriteString("}\n")
	return wrapper, &emittedCode{
		code:    builder.String(),
		imports: []string{stdImportJSON, stdImportFmt},
	}, nil
}

func wrapTBGEncounterDB(_, _ string) (string, *emittedCode, error) {
	return "TBGEncounterDBPoly", &emittedCode{}, nil
}

func tbgFieldName(className string) string {
	name := strings.TrimPrefix(className, "TBG")
	name = strings.TrimSuffix(name, "EncounterDB")
	if name == "" {
		return className
	}
	return name
}

func emitTBGEncounterDB(declaration *schema.Declaration) (*emittedCode, error) {
	if declaration.Polymorphic == nil || len(declaration.Polymorphic.Cases) == 0 {
		return &emittedCode{}, nil
	}

	cases := slices.Clone(declaration.Polymorphic.Cases)
	slices.SortFunc(cases, func(a, b schema.PolymorphicCase) int {
		return cmp.Compare(a.ClassName, b.ClassName)
	})

	const wrapper = "TBGEncounterDBPoly"
	var builder strings.Builder
	writeTBGEncounterStruct(&builder, wrapper, declaration.Name, cases)
	writeTBGEncounterMarshal(&builder, wrapper, cases)
	writeTBGEncounterUnmarshal(&builder, wrapper, cases)
	return &emittedCode{
		code:    builder.String(),
		imports: []string{stdImportJSON, stdImportFmt},
	}, nil
}

func writeTBGEncounterStruct(builder *strings.Builder, wrapper, declName string, cases []schema.PolymorphicCase) {
	fmt.Fprintf(builder, "\n// %s is a polymorphic wrapper for %s. It holds one pointer per\n", wrapper, declName)
	builder.WriteString("// concrete subclass; exactly one is non-nil after Unmarshal. The\n")
	builder.WriteString("// concrete subtype is selected from the \"type\" wire field (FlatData.TBGObjectType).\n")
	fmt.Fprintf(builder, "type %s struct {\n", wrapper)
	for _, polymorphicCase := range cases {
		fmt.Fprintf(builder, "\t%s *%s\n", tbgFieldName(polymorphicCase.ClassName), polymorphicCase.ClassName)
	}
	builder.WriteString("}\n\n")
}

func writeTBGEncounterMarshal(builder *strings.Builder, wrapper string, cases []schema.PolymorphicCase) {
	fmt.Fprintf(builder, "func (p %s) MarshalJSON() ([]byte, error) {\n", wrapper)
	builder.WriteString("\tvar (\n\t\tout []byte\n\t\terr error\n\t)\n")
	builder.WriteString("\tswitch {\n")
	for _, polymorphicCase := range cases {
		field := tbgFieldName(polymorphicCase.ClassName)
		fmt.Fprintf(builder, "\tcase p.%s != nil:\n\t\tout, err = json.Marshal(p.%s)\n", field, field)
	}
	builder.WriteString("\tdefault:\n\t\treturn []byte(\"null\"), nil\n\t}\n")
	builder.WriteString("\tif err != nil {\n")
	fmt.Fprintf(builder, "\t\treturn nil, fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n\treturn out, nil\n}\n\n")
}

func writeTBGEncounterUnmarshal(builder *strings.Builder, wrapper string, cases []schema.PolymorphicCase) {
	fmt.Fprintf(builder, "func (p *%s) UnmarshalJSON(data []byte) error {\n", wrapper)
	builder.WriteString("\tvar probe struct {\n\t\tType int `json:\"type\"`\n\t}\n")
	builder.WriteString("\tif err := json.Unmarshal(data, &probe); err != nil {\n")
	fmt.Fprintf(builder, "\t\treturn fmt.Errorf(\"%s: probe type: %%w\", err)\n", wrapper)
	builder.WriteString("\t}\n\tswitch probe.Type { //nolint:mnd // FlatData.TBGObjectType discriminator\n")
	for _, polymorphicCase := range cases {
		values := slices.Clone(polymorphicCase.Discriminators)
		slices.Sort(values)
		labels := make([]string, len(values))
		for i, value := range values {
			labels[i] = strconv.Itoa(value)
		}
		field := tbgFieldName(polymorphicCase.ClassName)
		fmt.Fprintf(builder, "\tcase %s:\n", strings.Join(labels, ", "))
		fmt.Fprintf(builder, "\t\tp.%s = &%s{}\n", field, polymorphicCase.ClassName)
		fmt.Fprintf(builder, "\t\tif err := json.Unmarshal(data, p.%s); err != nil {\n", field)
		fmt.Fprintf(builder, "\t\t\treturn fmt.Errorf(\"%s: %%w\", err)\n", wrapper)
		builder.WriteString("\t\t}\n\t\treturn nil\n")
	}
	builder.WriteString("\tdefault:\n")
	fmt.Fprintf(builder, "\t\treturn fmt.Errorf(\"%s: unknown type %%d\", probe.Type)\n", wrapper)
	builder.WriteString("\t}\n}\n")
}

package types

import "testing"

func TestParseConverterRecognizesSupportedCSharpConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want ConverterKind
	}{
		{name: "", want: ConverterNone},
		{name: "StringEnumConverter", want: ConverterStringEnum},
		{name: "KillLogCollectionConverter", want: ConverterKillLogCollection},
		{name: "VectorConverter", want: ConverterVector},
		{name: "TBGHexLocationConverter", want: ConverterTBGHexLocation},
		{name: "JsonStringConverter", want: ConverterJSONString},
		{name: "TBGEncounterDBConverter", want: ConverterTBGEncounterDB},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseConverter(tt.name)
			if err != nil {
				t.Fatalf("ParseConverter(%q) error = %v", tt.name, err)
			}
			if got != tt.want {
				t.Errorf("ParseConverter(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestParseConverterRejectsUnknownConverter(t *testing.T) {
	t.Parallel()

	if _, err := ParseConverter("MysteryConverter"); err == nil {
		t.Fatal("ParseConverter() error = nil, want non-nil")
	}
}

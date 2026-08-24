package convert

import (
	"bytes"
	"strings"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter"
)

func TestConvertCmdHelpDescribesTargetsAndConditionalModule(t *testing.T) {
	t.Parallel()

	cmd := NewConvertCmd()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	if err := cmd.Help(); err != nil {
		t.Fatalf("render convert help: %v", err)
	}

	help := output.String()
	for _, fragment := range []string{
		"Convert decompiled C# models into Go and Python source code",
		"Go module base path (required when target go is selected)",
		"Output target: go or python",
	} {
		if !strings.Contains(help, fragment) {
			t.Errorf("help does not contain %q:\n%s", fragment, help)
		}
	}
}

func TestConvertCmdValidateTargets(t *testing.T) {
	tests := []struct {
		name       string
		targets    []string
		modulePath string
		want       []converter.Target
		wantErr    string
	}{
		{
			name:       "defaults to go",
			modulePath: "example/module",
			want:       []converter.Target{converter.TargetGo},
		},
		{
			name:    "accepts python without module",
			targets: []string{"python"},
			want:    []converter.Target{converter.TargetPython},
		},
		{
			name:       "normalizes and deduplicates targets in first seen order",
			targets:    []string{" GO, python ", "go"},
			modulePath: "example/module",
			want:       []converter.Target{converter.TargetGo, converter.TargetPython},
		},
		{
			name:    "requires module for go",
			targets: []string{"go"},
			wantErr: "--module is required when target go is selected",
		},
		{
			name:       "rejects unknown target",
			targets:    []string{"ruby"},
			modulePath: "example/module",
			wantErr:    "unknown target \"ruby\"",
		},
		{
			name:       "rejects empty target",
			targets:    []string{"go,"},
			modulePath: "example/module",
			wantErr:    "unknown target \"\"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := (&convertCmd{targets: tt.targets, modulePath: tt.modulePath}).validate()
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("validate() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("validate() error = %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("validate() targets = %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("validate() targets = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

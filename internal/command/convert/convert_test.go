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
		"Go module base path (required when target go or go-memorypack is selected)",
		"Output target: go, python, go-memorypack",
		"--roots",
		"required unless --roots is set",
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
		namespace  string
		roots      []string
		want       []converter.Target
		wantRoots  []string
		wantErr    string
	}{
		{
			name:       "defaults to go",
			modulePath: "example/module",
			namespace:  "MX.NetworkProtocol",
			want:       []converter.Target{converter.TargetGo},
		},
		{
			name:      "accepts python without module",
			targets:   []string{"python"},
			namespace: "MX.NetworkProtocol",
			want:      []converter.Target{converter.TargetPython},
		},
		{
			name:       "normalizes and deduplicates targets in first seen order",
			targets:    []string{" GO, python ", "go"},
			modulePath: "example/module",
			namespace:  "MX.NetworkProtocol",
			want:       []converter.Target{converter.TargetGo, converter.TargetPython},
		},
		{
			name:      "requires module for go",
			targets:   []string{"go"},
			namespace: "MX.NetworkProtocol",
			wantErr:   "--module is required when target go is selected",
		},
		{
			name:    "requires module for go-memorypack",
			targets: []string{"go-memorypack"},
			roots:   []string{"MX.GameData.DAO.Battle.LogicEffectDAO"},
			wantErr: "--module is required when target go-memorypack is selected",
		},
		{
			name:       "accepts go-memorypack with roots and without namespace",
			targets:    []string{"go-memorypack"},
			modulePath: "example/dao",
			roots:      []string{"MX.GameData.DAO.Battle.LogicEffectDAO, MX.AppData.DAO.Battle.SkillVisualDAO", "MX.GameData.DAO.Battle.LogicEffectDAO"},
			want:       []converter.Target{converter.TargetGoMemoryPack},
			wantRoots:  []string{"MX.GameData.DAO.Battle.LogicEffectDAO", "MX.AppData.DAO.Battle.SkillVisualDAO"},
		},
		{
			name:       "requires namespace when roots not set",
			targets:    []string{"go"},
			modulePath: "example/module",
			wantErr:    "--namespace is required when --roots is not set",
		},
		{
			name:       "rejects empty root in csv",
			targets:    []string{"go-memorypack"},
			modulePath: "example/dao",
			roots:      []string{"MX.Root,"},
			wantErr:    "invalid empty root type in --roots",
		},
		{
			name:       "rejects unknown target",
			targets:    []string{"ruby"},
			modulePath: "example/module",
			namespace:  "MX.NetworkProtocol",
			wantErr:    "unknown target \"ruby\"",
		},
		{
			name:       "rejects empty target",
			targets:    []string{"go,"},
			modulePath: "example/module",
			namespace:  "MX.NetworkProtocol",
			wantErr:    "unknown target \"\"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotRoots, err := (&convertCmd{
				targets:    tt.targets,
				modulePath: tt.modulePath,
				namespace:  tt.namespace,
				roots:      tt.roots,
			}).validate()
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
			if len(gotRoots) != len(tt.wantRoots) {
				t.Fatalf("validate() roots = %v, want %v", gotRoots, tt.wantRoots)
			}
			for i := range tt.wantRoots {
				if gotRoots[i] != tt.wantRoots[i] {
					t.Fatalf("validate() roots = %v, want %v", gotRoots, tt.wantRoots)
				}
			}
		})
	}
}

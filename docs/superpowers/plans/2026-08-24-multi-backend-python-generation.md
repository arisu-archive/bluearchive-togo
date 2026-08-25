# Multi-Backend Python Generation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Extend the existing C# model converter so one parse can generate backward-compatible Go artifacts, Pydantic v2 Python artifacts, or both.

**Architecture:** Keep `pkg/parser` and `pkg/converter/types` as the shared frontend and introduce a backend contract that returns validated relative-path artifacts. Adapt the existing Go generator behind that contract, add a program-level Python generator that emits `models.py` and `__init__.py`, then make `Converter` parse once, resolve a target-appropriate class set from the shared registry, and generate every selected backend in memory before writing any artifact.

**Tech Stack:** Go 1.24.3, Cobra, tree-sitter C#, Go standard library, generated Python 3.11+, generated Pydantic v2 source.

**Spec:** `docs/superpowers/specs/2026-08-24-multi-backend-python-generation-design.md`

## Global Constraints

- Preserve existing Go output byte-for-byte for identical input and Go options.
- Omitting `--target` selects only Go.
- Python-only output is `models.py` plus `__init__.py` directly below `--output`.
- Multi-target output is rooted at `<output>/go/` and `<output>/python/`.
- Parse C# once; do not create one parser/registry per target.
- Apply namespace mappings while resolving Go jobs only; Python jobs resolve from the same registry without Go import mappings.
- Generate every selected backend successfully and validate every artifact path before writing the first file.
- Keep `Writer.WriteFile` available for compatibility.
- Do not add Pydantic or Python dependencies to `go.mod`.
- Generated Python targets Python 3.11 or newer and Pydantic v2.
- Do not install tools, Python packages, or dependencies.
- Do not delete or move existing source files.
- Do not run or plan Git/VCS mutations until the external VCS policy is available and separately authorizes them. Each task ends with a reviewer checkpoint instead of a commit.

---

## File Structure

### Shared backend and writing

- Create `pkg/converter/backend/backend.go`: `Artifact` and `Backend` contracts.
- Create `pkg/converter/backend/go.go`: thin adapter around the existing Go mapper/generator.
- Create `pkg/converter/backend/go_test.go`: regression tests for existing helper and per-class artifacts.
- Modify `pkg/writer/writer.go`: batch validation and artifact writing while retaining `WriteFile`.
- Create `pkg/writer/writer_test.go`: path rejection and all-before-write tests.

### Orchestration and CLI

- Modify `pkg/converter/options.go`: target constants, parsing, and `WithTargets`.
- Modify `pkg/converter/converter.go`: selected-backend construction, generation, prefixing, and batch writing.
- Create `pkg/converter/converter_test.go`: default, Python-only, multi-target, and generation-failure tests.
- Modify `internal/command/convert/convert.go`: `--target` flag and conditional module validation.
- Create `internal/command/convert/convert_test.go`: command-option validation tests.

### Python generation

- Create `pkg/generator/python/naming.go`: deterministic snake_case and Python-keyword escaping.
- Create `pkg/generator/python/mapper.go`: recursive C#-to-Python type mapping and Python default literal mapping.
- Create `pkg/generator/python/generator.go`: deterministic Pydantic module and package initializer generation.
- Create `pkg/generator/python/special_converters.go`: Python equivalents of registered custom converter handlers.
- Create `pkg/generator/python/generator_test.go`: mapper, model, default, custom-converter, determinism, and syntax fixtures.

### Documentation

- Modify `README.md`: targets, layouts, Python requirements, mappings, and examples.

---

### Task 1: Define backend artifacts and secure batch writing

**Files:**

- Create: `pkg/converter/backend/backend.go`
- Modify: `pkg/writer/writer.go:1-50`
- Test: `pkg/writer/writer_test.go`

**Interfaces:**

- Consumes: `*types.ClassInfo` and `*types.Registry` from `pkg/converter/types`.
- Produces: `backend.Artifact`, `backend.Backend`, `(*Writer).ValidateArtifacts`, and `(*Writer).WriteArtifacts` for all later tasks.

- [ ] **Step 1: Write failing writer path-validation tests**

Create `pkg/writer/writer_test.go` with table tests that require validation to reject empty, absolute, and parent-traversal paths and require a rejected batch to write nothing:

```go
package writer

import (
	"path/filepath"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
	"github.com/stretchr/testify/require"
)

func TestValidateArtifactsRejectsUnsafePaths(t *testing.T) {
	t.Parallel()

	abs := filepath.Join(t.TempDir(), "absolute.py")
	tests := []struct {
		name string
		path string
	}{
		{name: "empty", path: ""},
		{name: "dot", path: "."},
		{name: "parent", path: "../escape.py"},
		{name: "nested parent", path: "models/../../escape.py"},
		{name: "absolute", path: abs},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := NewWriter(t.TempDir())
			err := w.ValidateArtifacts([]backend.Artifact{{Path: tt.path, Content: []byte("x")}})
			require.Error(t, err)
		})
	}
}

func TestWriteArtifactsValidatesEntireBatchBeforeWriting(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	w := NewWriter(root)
	err := w.WriteArtifacts([]backend.Artifact{
		{Path: "models.py", Content: []byte("valid")},
		{Path: "../escape.py", Content: []byte("invalid")},
	})
	require.Error(t, err)
	require.NoFileExists(t, filepath.Join(root, "models.py"))
}

func TestWriteArtifactsWritesNestedFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	w := NewWriter(root)
	err := w.WriteArtifacts([]backend.Artifact{
		{Path: "python/models.py", Content: []byte("from __future__ import annotations\n")},
	})
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(root, "python", "models.py"))
}
```

- [ ] **Step 2: Run the writer tests and confirm the contract is absent**

Run:

```text
go test ./pkg/writer -run 'Test(ValidateArtifacts|WriteArtifacts)' -count=1
```

Expected: compilation fails because `backend.Artifact`, `ValidateArtifacts`, and `WriteArtifacts` do not exist.

- [ ] **Step 3: Add the backend contract**

Create `pkg/converter/backend/backend.go`:

```go
package backend

import "github.com/arisu-archive/bluearchive-togo/pkg/converter/types"

type Artifact struct {
	Path    string
	Content []byte
}

type Backend interface {
	Name() string
	Generate(classes []*types.ClassInfo, registry *types.Registry) ([]Artifact, error)
}
```

- [ ] **Step 4: Implement validate-first artifact writing**

In `pkg/writer/writer.go`, retain `Writer`, `NewWriter`, `WriteFile`, and `EnsureOutputDir`. Add these imports and methods; make `WriteFile` delegate to `WriteArtifacts`:

```go
import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
)

func (w *Writer) ValidateArtifacts(artifacts []backend.Artifact) error {
	for _, artifact := range artifacts {
		clean := filepath.Clean(artifact.Path)
		if artifact.Path == "" || clean == "." {
			return fmt.Errorf("invalid empty artifact path")
		}
		if filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
			return fmt.Errorf("artifact path must be relative: %s", artifact.Path)
		}
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("artifact path escapes output directory: %s", artifact.Path)
		}
		fullPath := filepath.Join(w.outputDir, clean)
		rel, err := filepath.Rel(w.outputDir, fullPath)
		if err != nil {
			return fmt.Errorf("resolve artifact path %s: %w", artifact.Path, err)
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("artifact path escapes output directory: %s", artifact.Path)
		}
	}
	return nil
}

func (w *Writer) WriteArtifacts(artifacts []backend.Artifact) error {
	if err := w.ValidateArtifacts(artifacts); err != nil {
		return err
	}
	for _, artifact := range artifacts {
		fullPath := filepath.Join(w.outputDir, filepath.Clean(artifact.Path))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			return fmt.Errorf("create parent directory for %s: %w", artifact.Path, err)
		}
		if err := os.WriteFile(fullPath, artifact.Content, 0o644); err != nil {
			return fmt.Errorf("write artifact %s: %w", artifact.Path, err)
		}
	}
	return nil
}

func (w *Writer) WriteFile(filename string, content string) error {
	return w.WriteArtifacts([]backend.Artifact{{Path: filename, Content: []byte(content)}})
}
```

- [ ] **Step 5: Run focused and package tests**

Run:

```text
go test ./pkg/writer -count=1
```

Expected: all writer tests pass.

- [ ] **Step 6: Reviewer checkpoint**

Confirm the task changes only the three listed files, `WriteFile` still exists, and the complete batch is validated before `MkdirAll` or `WriteFile` executes.

---

### Task 2: Adapt the existing Go generator to the backend contract

**Files:**

- Create: `pkg/converter/backend/go.go`
- Test: `pkg/converter/backend/go_test.go`

**Interfaces:**

- Consumes: `Backend`, `Artifact`, `types.Mapper`, `generator.Generator`, `generator.GetUnityTypesFile`, and `generator.GetMxTypesFile`.
- Produces: `GoConfig`, `NewGo`, `(*Go).Name`, and `(*Go).Generate` for converter orchestration.

- [ ] **Step 1: Write a failing Go-backend regression test**

Create `pkg/converter/backend/go_test.go`:

```go
package backend

import (
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
	"github.com/stretchr/testify/require"
)

func TestGoBackendProducesExistingArtifacts(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	class := &types.ClassInfo{
		Name:      "AccountInfo",
		Namespace: "MX.NetworkProtocol",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true},
		},
	}
	require.NoError(t, registry.Register(class))

	b := NewGo(GoConfig{PackageName: "networkprotocol"})
	artifacts, err := b.Generate([]*types.ClassInfo{class}, registry)
	require.NoError(t, err)
	require.Equal(t, "go", b.Name())
	require.Len(t, artifacts, 3)
	require.Equal(t, "unity_types.go", artifacts[0].Path)
	require.Equal(t, "mx_types.go", artifacts[1].Path)
	require.Equal(t, "AccountInfo.go", artifacts[2].Path)

	direct := generator.NewGenerator(types.NewMapper(registry, nil, nil), "networkprotocol")
	wantClass, err := direct.GenerateFile(class)
	require.NoError(t, err)
	require.Equal(t, generator.GetUnityTypesFile("networkprotocol"), string(artifacts[0].Content))
	require.Equal(t, generator.GetMxTypesFile("networkprotocol"), string(artifacts[1].Content))
	require.Equal(t, wantClass, string(artifacts[2].Content))
}
```

- [ ] **Step 2: Run the test and confirm the adapter is absent**

Run:

```text
go test ./pkg/converter/backend -run TestGoBackendProducesExistingArtifacts -count=1
```

Expected: compilation fails because `GoConfig` and `NewGo` do not exist.

- [ ] **Step 3: Implement the thin Go adapter**

Create `pkg/converter/backend/go.go` with deterministic artifact ordering and the existing generator calls:

```go
package backend

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/arisu-archive/bluearchive-togo/pkg/generator"
)

type GoConfig struct {
	PackageName       string
	NamespaceMappings map[string]string
	ImportAliases     map[string]string
	OmitEmpty         bool
	OmitZero          bool
}

type Go struct {
	config GoConfig
}

func NewGo(config GoConfig) *Go {
	return &Go{config: config}
}

func (g *Go) Name() string {
	return "go"
}

func (g *Go) Generate(classes []*types.ClassInfo, registry *types.Registry) ([]Artifact, error) {
	mapper := types.NewMapper(registry, g.config.NamespaceMappings, g.config.ImportAliases)
	gen := generator.NewGenerator(
		mapper,
		g.config.PackageName,
		generator.WithOmitEmpty(g.config.OmitEmpty),
		generator.WithOmitZero(g.config.OmitZero),
	)
	artifacts := []Artifact{
		{Path: "unity_types.go", Content: []byte(generator.GetUnityTypesFile(g.config.PackageName))},
		{Path: "mx_types.go", Content: []byte(generator.GetMxTypesFile(g.config.PackageName))},
	}

	ordered := append([]*types.ClassInfo(nil), classes...)
	sort.Slice(ordered, func(i, j int) bool {
		left := ordered[i].Namespace + "." + ordered[i].Name
		right := ordered[j].Namespace + "." + ordered[j].Name
		return left < right
	})
	for _, class := range ordered {
		content, err := gen.GenerateFile(class)
		if err != nil {
			return nil, fmt.Errorf("generate %s: %w", class.Name, err)
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		artifacts = append(artifacts, Artifact{Path: class.Name + ".go", Content: []byte(content)})
	}
	return artifacts, nil
}
```

- [ ] **Step 4: Run backend and existing generator tests**

Run:

```text
go test ./pkg/converter/backend ./pkg/generator -count=1
```

Expected: all tests pass and the new adapter test confirms the existing filenames/content.

- [ ] **Step 5: Reviewer checkpoint**

Confirm the adapter contains no new Go-emission heuristics and delegates all type/code generation to existing packages.

---

### Task 3: Add target parsing and CLI validation

**Files:**

- Modify: `pkg/converter/options.go:1-54`
- Modify: `pkg/converter/converter.go:18-43`
- Modify: `internal/command/convert/convert.go:1-103`
- Test: `internal/command/convert/convert_test.go`

**Interfaces:**

- Consumes: Cobra string-slice flags and the existing converter functional options.
- Produces: `Target`, `TargetGo`, `TargetPython`, `ParseTargets`, `WithTargets`, and `(*convertCmd).validate`.

- [ ] **Step 1: Write failing target and command-validation tests**

Create `internal/command/convert/convert_test.go`:

```go
package convert

import (
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter"
	"github.com/stretchr/testify/require"
)

func TestConvertCmdValidateTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		targets    []string
		modulePath string
		want       []converter.Target
		wantErr    string
	}{
		{name: "default go", modulePath: "example/module", want: []converter.Target{converter.TargetGo}},
		{name: "python only", targets: []string{"python"}, want: []converter.Target{converter.TargetPython}},
		{name: "both deduplicated", targets: []string{"go,python", "go"}, modulePath: "example/module", want: []converter.Target{converter.TargetGo, converter.TargetPython}},
		{name: "go needs module", targets: []string{"go"}, wantErr: "--module is required when target go is selected"},
		{name: "unknown", targets: []string{"ruby"}, wantErr: "unknown target \"ruby\""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := &convertCmd{targets: tt.targets, modulePath: tt.modulePath}
			got, err := cmd.validate()
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
```

- [ ] **Step 2: Run the command test and confirm target APIs are absent**

Run:

```text
go test ./internal/command/convert -run TestConvertCmdValidateTargets -count=1
```

Expected: compilation fails because the target types, `targets` field, and `validate` method do not exist.

- [ ] **Step 3: Add normalized target parsing and converter options**

Add to `pkg/converter/options.go`:

```go
import (
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
)

type Target string

const (
	TargetGo     Target = "go"
	TargetPython Target = "python"
)

func ParseTargets(values []string) ([]Target, error) {
	if len(values) == 0 {
		return []Target{TargetGo}, nil
	}
	seen := make(map[Target]bool)
	result := make([]Target, 0, 2)
	for _, value := range values {
		for _, raw := range strings.Split(value, ",") {
			name := Target(strings.ToLower(strings.TrimSpace(raw)))
			if name != TargetGo && name != TargetPython {
				return nil, fmt.Errorf("unknown target %q", raw)
			}
			if !seen[name] {
				seen[name] = true
				result = append(result, name)
			}
		}
	}
	return result, nil
}

func WithTargets(targets ...Target) Option {
	return func(c *Converter) {
		c.targets = append([]Target(nil), targets...)
	}
}
```

Ensure the existing `logrus` import remains present exactly once.

In `pkg/converter/converter.go`, add `targets []Target` to `Converter` and initialize `targets: []Target{TargetGo}` in `NewConverter`. Retain every existing field and initializer.

- [ ] **Step 4: Add the CLI flag and conditional module validation**

In `internal/command/convert/convert.go`:

1. Add `targets []string` to `convertCmd`.
2. Remove `cmd.MarkFlagRequired("module")` while retaining the flag.
3. Register `cmd.Flags().StringSliceVar(&c.targets, "target", nil, "Output target: go or python (optional, repeatable; default go)")`.
4. Add this validation method and call it at the start of `execute`:

```go
func (c *convertCmd) validate() ([]converter.Target, error) {
	targets, err := converter.ParseTargets(c.targets)
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if target == converter.TargetGo && strings.TrimSpace(c.modulePath) == "" {
			return nil, fmt.Errorf("--module is required when target go is selected")
		}
	}
	return targets, nil
}
```

At the start of `execute`, use:

```go
targets, err := c.validate()
if err != nil {
	return err
}
```

Pass `converter.WithTargets(targets...)` to `NewConverter`.

- [ ] **Step 5: Run focused tests**

Run:

```text
go test ./internal/command/convert ./pkg/converter -count=1
```

Expected: command validation and converter package tests pass with the target state added in Step 3.

- [ ] **Step 6: Reviewer checkpoint**

Confirm Python-only validation accepts an empty module, default behavior is Go, and repeated/comma-separated targets preserve first-seen order.

---

### Task 4: Add target-independent artifact orchestration

**Files:**

- Modify: `pkg/converter/converter.go:1-222`
- Test: `pkg/converter/converter_test.go`

**Interfaces:**

- Consumes: `backend.Backend`, `backend.Artifact`, target-specific class slices, and the parsed class registry.
- Produces: `generationJob`, `(*Converter).generateArtifacts`, and target-prefix behavior used when concrete backends are wired in Task 8.

- [ ] **Step 1: Write failing prefix and failure-atomicity tests**

Create `pkg/converter/converter_test.go` in package `converter`. Define a fake backend and test the unexported orchestration helper directly:

```go
package converter

import (
	"errors"
	"path"
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/stretchr/testify/require"
)

type fakeBackend struct {
	name      string
	artifacts []backend.Artifact
	err       error
}

func (f fakeBackend) Name() string { return f.name }

func (f fakeBackend) Generate(_ []*types.ClassInfo, _ *types.Registry) ([]backend.Artifact, error) {
	return f.artifacts, f.err
}

func TestGenerateArtifactsPrefixesMultipleTargets(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts(types.NewRegistry(), []generationJob{
		{backend: fakeBackend{name: "go", artifacts: []backend.Artifact{{Path: "A.go", Content: []byte("go")}}}},
		{backend: fakeBackend{name: "python", artifacts: []backend.Artifact{{Path: "models.py", Content: []byte("py")}}}},
	})
	require.NoError(t, err)
	require.Equal(t, []string{path.Join("go", "A.go"), path.Join("python", "models.py")}, []string{artifacts[0].Path, artifacts[1].Path})
}

func TestGenerateArtifactsReturnsNoArtifactsWhenBackendFails(t *testing.T) {
	t.Parallel()

	c := &Converter{}
	artifacts, err := c.generateArtifacts(types.NewRegistry(), []generationJob{
		{backend: fakeBackend{name: "go", artifacts: []backend.Artifact{{Path: "A.go", Content: []byte("go")}}}},
		{backend: fakeBackend{name: "python", err: errors.New("boom")}},
	})
	require.EqualError(t, err, "generate python artifacts: boom")
	require.Nil(t, artifacts)
}
```

- [ ] **Step 2: Run the converter tests and confirm orchestration is absent**

Run:

```text
go test ./pkg/converter -run TestGenerateArtifacts -count=1
```

Expected: compilation fails because `generateArtifacts` does not exist.

- [ ] **Step 3: Implement target-independent in-memory orchestration**

In `pkg/converter/converter.go`:

- Add imports for `path` and `pkg/converter/backend`.
- Add this helper without changing the existing `Convert` or `generateCode` path yet; concrete backend wiring waits until the Python backend exists in Task 7:

```go
type generationJob struct {
	backend backend.Backend
	classes []*types.ClassInfo
}

func (c *Converter) generateArtifacts(
	registry *types.Registry,
	jobs []generationJob,
) ([]backend.Artifact, error) {
	multiple := len(jobs) > 1
	var result []backend.Artifact
	for _, job := range jobs {
		generated, err := job.backend.Generate(job.classes, registry)
		if err != nil {
			return nil, fmt.Errorf("generate %s artifacts: %w", job.backend.Name(), err)
		}
		for _, artifact := range generated {
			if multiple {
				artifact.Path = path.Join(job.backend.Name(), artifact.Path)
			}
			result = append(result, artifact)
		}
	}
	return result, nil
}
```

- [ ] **Step 4: Enforce target validity in programmatic converter validation**

Extend `validateInputs`:

```go
if len(c.targets) == 0 {
	return fmt.Errorf("at least one output target is required")
}
for _, target := range c.targets {
	if target != TargetGo && target != TargetPython {
		return fmt.Errorf("unknown target %q", target)
	}
	if target == TargetGo && strings.TrimSpace(c.modulePath) == "" {
		return fmt.Errorf("module path is required for Go output")
	}
}
```

Update existing tests or fixtures constructing `Converter` directly to supply `WithModulePath("example/module")` when they run `Convert` with the default Go target.

- [ ] **Step 5: Run converter and Go regression tests**

Run:

```text
go test ./pkg/converter/... ./pkg/generator ./pkg/writer -count=1
```

Expected: all tests pass. The fake-backend failure returns no artifacts, and the still-active existing Go conversion path remains unchanged.

- [ ] **Step 6: Reviewer checkpoint**

Confirm the helper performs no filesystem writes, passes each backend its own class slice, discards earlier artifacts when a later backend fails, and uses deterministic slash-separated prefixes only when more than one backend is selected.

---

### Task 5: Implement Python naming, type mapping, and default literals

**Files:**

- Create: `pkg/generator/python/naming.go`
- Create: `pkg/generator/python/mapper.go`
- Test: `pkg/generator/python/generator_test.go`

**Interfaces:**

- Consumes: raw C# type strings and `types.Registry` lookups.
- Produces: `toSnake`, `pythonIdentifier`, `TypeRef`, `NewMapper`, `(*Mapper).MapType`, and `(*Mapper).MapDefault` for Python module generation.

- [ ] **Step 1: Write failing naming and mapping table tests**

Start `pkg/generator/python/generator_test.go`:

```go
package python

import (
	"testing"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
	"github.com/stretchr/testify/require"
)

func TestPythonIdentifier(t *testing.T) {
	t.Parallel()
	require.Equal(t, "user_id", pythonIdentifier("UserId"))
	require.Equal(t, "tbg_object_type", pythonIdentifier("TBGObjectType"))
	require.Equal(t, "class_", pythonIdentifier("class"))
	require.Equal(t, "None_", pythonEnumMember("None"))
	require.Equal(t, "Active", pythonEnumMember("Active"))
}

func TestMapperMapsCSharpTypes(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	require.NoError(t, registry.Register(&types.ClassInfo{Name: "AccountInfo", Namespace: "MX"}))
	mapper := NewMapper(registry)

	tests := []struct {
		input string
		want  string
	}{
		{input: "int", want: "int"},
		{input: "string", want: "str"},
		{input: "DateTime", want: "datetime"},
		{input: "TimeSpan", want: "timedelta"},
		{input: "int?", want: "int | None"},
		{input: "List<AccountInfo>", want: "list[AccountInfo]"},
		{input: "Dictionary<string, List<int>>", want: "dict[str, list[int]]"},
		{input: "Tuple<int, string>", want: "tuple[int, str]"},
		{input: "TypedJsonWrapper<AccountInfo>", want: "AccountInfo"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := mapper.MapType(tt.input, "MX", "Holder")
			require.NoError(t, err)
			require.Equal(t, tt.want, got.Expr)
		})
	}
}

func TestMapperMapsDefaults(t *testing.T) {
	t.Parallel()
	mapper := NewMapper(types.NewRegistry())
	tests := map[string]string{
		"null":        "None",
		"true":        "True",
		"false":       "False",
		"42":          "42",
		"1.5f":        "1.5",
		"\"hello\"": "\"hello\"",
		"Mode.Active": "Mode.Active",
		"Mode.None":   "Mode.None_",
	}
	for input, want := range tests {
		got, err := mapper.MapDefault(input)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}
```

- [ ] **Step 2: Run the tests and confirm mapper symbols are absent**

Run:

```text
go test ./pkg/generator/python -run 'Test(PythonIdentifier|Mapper)' -count=1
```

Expected: compilation fails because the Python generator package files and functions do not exist.

- [ ] **Step 3: Implement deterministic Python identifiers**

Create `pkg/generator/python/naming.go`:

```go
package python

import (
	"regexp"
	"strings"
)

var (
	acronymBoundary = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	wordBoundary    = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	invalidPython   = regexp.MustCompile(`[^a-zA-Z0-9_]`)
)

var pythonKeywords = map[string]bool{
	"and": true, "as": true, "assert": true, "async": true, "await": true,
	"break": true, "case": true, "class": true, "continue": true, "def": true,
	"del": true, "elif": true, "else": true, "except": true, "False": true,
	"finally": true, "for": true, "from": true, "global": true, "if": true,
	"import": true, "in": true, "is": true, "lambda": true, "match": true,
	"None": true, "nonlocal": true, "not": true, "or": true, "pass": true,
	"raise": true, "return": true, "True": true, "try": true, "while": true,
	"with": true, "yield": true,
}

func toSnake(name string) string {
	name = invalidPython.ReplaceAllString(name, "_")
	name = acronymBoundary.ReplaceAllString(name, `${1}_${2}`)
	name = wordBoundary.ReplaceAllString(name, `${1}_${2}`)
	return strings.ToLower(strings.Trim(name, "_"))
}

func pythonIdentifier(name string) string {
	result := toSnake(name)
	if result == "" {
		result = "field"
	}
	if result[0] >= '0' && result[0] <= '9' {
		result = "field_" + result
	}
	if pythonKeywords[result] {
		result += "_"
	}
	return result
}

func pythonEnumMember(name string) string {
	result := invalidPython.ReplaceAllString(strings.TrimSpace(name), "_")
	if result == "" {
		result = "Value"
	}
	if result[0] >= '0' && result[0] <= '9' {
		result = "Value_" + result
	}
	if pythonKeywords[result] {
		result += "_"
	}
	return result
}
```

- [ ] **Step 4: Implement recursive C# type mapping**

Create `pkg/generator/python/mapper.go` with these declarations and rules:

```go
package python

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

type TypeRef struct {
	Expr    string
	Imports []string
}

type Mapper struct {
	registry *types.Registry
}

func NewMapper(registry *types.Registry) *Mapper {
	return &Mapper{registry: registry}
}

var pythonPrimitiveTypes = map[string]TypeRef{
	"int": {Expr: "int"}, "Int32": {Expr: "int"},
	"long": {Expr: "int"}, "Int64": {Expr: "int"},
	"short": {Expr: "int"}, "byte": {Expr: "int"}, "sbyte": {Expr: "int"},
	"uint": {Expr: "int"}, "ulong": {Expr: "int"}, "ushort": {Expr: "int"},
	"float": {Expr: "float"}, "double": {Expr: "float"}, "decimal": {Expr: "float"},
	"bool": {Expr: "bool"}, "string": {Expr: "str"}, "char": {Expr: "str"},
	"object": {Expr: "Any", Imports: []string{"from typing import Any"}},
	"DateTime": {Expr: "datetime", Imports: []string{"from datetime import datetime"}},
	"System.DateTime": {Expr: "datetime", Imports: []string{"from datetime import datetime"}},
	"TimeSpan": {Expr: "timedelta", Imports: []string{"from datetime import timedelta"}},
	"System.TimeSpan": {Expr: "timedelta", Imports: []string{"from datetime import timedelta"}},
	"UnityEngine.Vector2": {Expr: "Vector2"}, "Vector2": {Expr: "Vector2"},
	"UnityEngine.Vector3": {Expr: "Vector3"}, "Vector3": {Expr: "Vector3"},
	"UnityEngine.Vector4": {Expr: "Vector4"}, "Vector4": {Expr: "Vector4"},
	"UnityEngine.Quaternion": {Expr: "Quaternion"}, "Quaternion": {Expr: "Quaternion"},
	"UnityEngine.Color": {Expr: "Color"}, "Color": {Expr: "Color"},
}

func (m *Mapper) MapType(csType, currentNamespace, currentClass string) (TypeRef, error) {
	csType = strings.TrimSpace(csType)
	if strings.HasSuffix(csType, "?") {
		inner, err := m.MapType(strings.TrimSuffix(csType, "?"), currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, err
		}
		inner.Expr += " | None"
		return inner, nil
	}
	if strings.HasSuffix(csType, "[]") {
		inner, err := m.MapType(strings.TrimSuffix(csType, "[]"), currentNamespace, currentClass)
		if err != nil {
			return TypeRef{}, err
		}
		inner.Expr = "list[" + inner.Expr + "]"
		return inner, nil
	}
	if ref, ok := pythonPrimitiveTypes[csType]; ok {
		return ref, nil
	}
	if strings.Contains(csType, "<") {
		return m.mapGeneric(csType, currentNamespace, currentClass)
	}
	class, err := m.registry.LookupByNameWithMappings(csType, currentNamespace, nil)
	if err != nil {
		return TypeRef{}, fmt.Errorf("map C# type %q: %w", csType, err)
	}
	return TypeRef{Expr: class.Name}, nil
}
```

Implement `mapGeneric` using `^([A-Za-z_][A-Za-z0-9_]*)<(.+)>$` and a `splitGenericArgs` scanner that tracks nested `<`/`>` depth. Map:

```go
switch genericName {
case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection",
	"Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
	return TypeRef{Expr: "list[" + refs[0].Expr + "]", Imports: mergeImports(refs)}, nil
case "KeyedCollection":
	return TypeRef{Expr: "list[" + refs[1].Expr + "]", Imports: mergeImports(refs)}, nil
case "Dictionary", "IDictionary", "IReadOnlyDictionary":
	return TypeRef{Expr: "dict[" + refs[0].Expr + ", " + refs[1].Expr + "]", Imports: mergeImports(refs)}, nil
case "KeyValuePair":
	return TypeRef{Expr: "tuple[" + refs[0].Expr + ", " + refs[1].Expr + "]", Imports: mergeImports(refs)}, nil
case "Nullable":
	return TypeRef{Expr: refs[0].Expr + " | None", Imports: mergeImports(refs)}, nil
case "TypedJsonWrapper":
	return refs[0], nil
case "Tuple", "ValueTuple":
	return TypeRef{Expr: "tuple[" + joinExprs(refs) + "]", Imports: mergeImports(refs)}, nil
default:
	return m.MapType(genericName, currentNamespace, currentClass)
}
```

Validate exact arity before indexing `refs`; errors must include the generic name and received argument count.

- [ ] **Step 5: Implement Python default literal mapping**

Add:

```go
var numericSuffix = regexp.MustCompile(`(?i)^([+-]?(?:\d+(?:\.\d*)?|\.\d+))(?:[fdm])$`)

func (m *Mapper) MapDefault(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	switch strings.ToLower(value) {
	case "null":
		return "None", nil
	case "true":
		return "True", nil
	case "false":
		return "False", nil
	}
	if strings.HasPrefix(value, "\"") && strings.HasSuffix(value, "\"") {
		decoded, err := strconv.Unquote(value)
		if err != nil {
			return "", fmt.Errorf("decode C# string default %s: %w", value, err)
		}
		return strconv.Quote(decoded), nil
	}
	if match := numericSuffix.FindStringSubmatch(value); len(match) == 2 {
		return match[1], nil
	}
	if _, err := strconv.ParseInt(value, 0, 64); err == nil {
		return value, nil
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return value, nil
	}
	if parts := strings.Split(value, "."); len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0] + "." + pythonEnumMember(parts[1]), nil
	}
	return "", fmt.Errorf("unsupported C# default literal %q", raw)
}
```

- [ ] **Step 6: Run mapper tests**

Run:

```text
go test ./pkg/generator/python -run 'Test(PythonIdentifier|Mapper)' -count=1
```

Expected: all naming, nested generic, nullable, custom reference, and default tests pass.

- [ ] **Step 7: Reviewer checkpoint**

Confirm mapping preserves C# source names for class references, uses Python `int` for all integer widths, and returns contextual errors instead of falling back to `Any` for unknown custom types.

---

### Task 6: Generate deterministic core Pydantic models

**Files:**

- Create: `pkg/generator/python/generator.go`
- Modify: `pkg/generator/python/generator_test.go`

**Interfaces:**

- Consumes: `backend.Backend`, `backend.Artifact`, `Mapper`, and parsed `types.ClassInfo` metadata.
- Produces: `New`, `(*Generator).Name`, `(*Generator).Generate`, `models.py`, and `__init__.py` artifacts.

- [ ] **Step 1: Write a failing core-generation test**

Add `strings` to the existing `generator_test.go` import block, then append:

```go
func TestGeneratorEmitsPydanticModelsAndEnums(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	mode := &types.ClassInfo{
		Name: "Mode", Namespace: "MX", IsEnum: true,
		EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Active"}},
	}
	displayMode := &types.ClassInfo{
		Name: "DisplayMode", Namespace: "MX", IsEnum: true, JsonConverter: "StringEnumConverter",
		EnumValues: []types.EnumValue{{Name: "None"}, {Name: "Active"}},
	}
	defaultMode := "Mode.None"
	defaultZero := "0"
	account := &types.ClassInfo{
		Name: "AccountInfo", Namespace: "MX",
		Properties: []types.PropertyInfo{
			{Name: "UserId", Type: "long", Modifiers: []string{"public"}, HasGetter: true, JsonName: stringPointer("user_id")},
			{Name: "Nickname", Type: "string?", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "Mode", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true},
			{Name: "DefaultMode", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultMode},
			{Name: "ModeName", Type: "Mode", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultMode, JsonConverter: "StringEnumConverter"},
			{Name: "Score", Type: "int", Modifiers: []string{"public"}, HasGetter: true, DefaultValue: &defaultZero, JsonNullHandling: "Ignore", JsonDefaultHandling: "IgnoreAndPopulate"},
		},
	}
	require.NoError(t, registry.Register(mode))
	require.NoError(t, registry.Register(displayMode))
	require.NoError(t, registry.Register(account))

	artifacts, err := New().Generate([]*types.ClassInfo{account, mode, displayMode}, registry)
	require.NoError(t, err)
	require.Len(t, artifacts, 2)
	require.Equal(t, "models.py", artifacts[0].Path)
	require.Equal(t, "__init__.py", artifacts[1].Path)

	models := string(artifacts[0].Content)
	require.Contains(t, models, "class Mode(IntEnum):")
	require.Contains(t, models, "    None_ = 0")
	require.Contains(t, models, "    Active = 1")
	require.Contains(t, models, "class DisplayMode(StrEnum):")
	require.Contains(t, models, `    None_ = "None"`)
	require.Contains(t, models, "class AccountInfo(_ArchiveModel):")
	require.Contains(t, models, `user_id: int = Field(alias="user_id")`)
	require.Contains(t, models, `nickname: str | None = Field(alias="Nickname")`)
	require.Contains(t, models, `default_mode: Mode = Field(default=Mode.None_, alias="DefaultMode")`)
	require.Contains(t, models, `mode_name: str = Field(default="None", alias="ModeName")`)
	require.Contains(t, models, `score: int = Field(default=0, alias="Score", json_schema_extra={"ba_omit_none": True, "ba_omit_default": True})`)
	require.Contains(t, models, "AccountInfo.model_rebuild()")

	initSource := string(artifacts[1].Content)
	require.Contains(t, initSource, "from .models import AccountInfo, DisplayMode, Mode")
	require.Equal(t, "__all__ = []\n", generateInit(nil))
}

func TestGeneratorOrdersBaseBeforeDerivedModel(t *testing.T) {
	t.Parallel()

	registry := types.NewRegistry()
	base := &types.ClassInfo{Name: "ZBase", Namespace: "MX"}
	child := &types.ClassInfo{Name: "AChild", Namespace: "MX", BaseTypes: []string{"ZBase"}}
	require.NoError(t, registry.Register(base))
	require.NoError(t, registry.Register(child))

	artifacts, err := New().Generate([]*types.ClassInfo{child, base}, registry)
	require.NoError(t, err)
	models := string(artifacts[0].Content)
	baseIndex := strings.Index(models, "class ZBase(")
	childIndex := strings.Index(models, "class AChild(ZBase):")
	require.NotEqual(t, -1, baseIndex)
	require.NotEqual(t, -1, childIndex)
	require.Less(t, baseIndex, childIndex)
}

func stringPointer(value string) *string { return &value }
```

- [ ] **Step 2: Run the test and confirm generator APIs are absent**

Run:

```text
go test ./pkg/generator/python -run TestGeneratorEmitsPydanticModelsAndEnums -count=1
```

Expected: compilation fails because `New` and `Generator` do not exist.

- [ ] **Step 3: Implement the program-level generator skeleton and stable ordering**

Create `pkg/generator/python/generator.go` with:

```go
package python

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/backend"
	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

type Generator struct{}

func New() *Generator { return &Generator{} }

func (g *Generator) Name() string { return "python" }

func (g *Generator) Generate(classes []*types.ClassInfo, registry *types.Registry) ([]backend.Artifact, error) {
	ordered, err := orderForEmission(classes, registry)
	if err != nil {
		return nil, err
	}
	mapper := NewMapper(registry)
	models, exported, err := generateModels(ordered, registry, mapper)
	if err != nil {
		return nil, err
	}
	initSource := generateInit(exported)
	return []backend.Artifact{
		{Path: "models.py", Content: []byte(models)},
		{Path: "__init__.py", Content: []byte(initSource)},
	}, nil
}
```

Implement `orderForEmission` as a stable topological traversal: sort candidate classes by fully-qualified name before visiting, visit every base class that is also present in the selected candidate set before its child, preserve that stable order for unrelated declarations, and return an error naming all involved classes if inheritance contains a cycle. This makes Python base-class expressions executable at import time while retaining deterministic output.

`generateInit` sorts exports and emits one deterministic line plus `__all__`:

```go
func generateInit(exported []string) string {
	ordered := append([]string(nil), exported...)
	sort.Strings(ordered)
	if len(ordered) == 0 {
		return "__all__ = []\n"
	}
	quoted := make([]string, len(ordered))
	for i, name := range ordered {
		quoted[i] = strconv.Quote(name)
	}
	return "from .models import " + strings.Join(ordered, ", ") + "\n\n__all__ = [" + strings.Join(quoted, ", ") + "]\n"
}
```

- [ ] **Step 4: Emit imports, shared helpers, and per-field serialization metadata**

`generateModels` must always emit this base preamble before generated declarations:

```python
from __future__ import annotations

from enum import IntEnum, StrEnum
from typing import Any

from pydantic import BaseModel, ConfigDict, Field, RootModel, field_serializer, field_validator, model_serializer, model_validator


class _ArchiveModel(BaseModel):
    model_config = ConfigDict(populate_by_name=True)

    @model_serializer(mode="wrap")
    def _archive_serialize(self, handler):
        data = handler(self)
        for name, field in type(self).model_fields.items():
            extra = field.json_schema_extra or {}
            value = getattr(self, name)
            omit_none = extra.get("ba_omit_none", False) and value is None
            omit_default = (
                extra.get("ba_omit_default", False)
                and not field.is_required()
                and value == field.default
            )
            if omit_none or omit_default:
                data.pop(name, None)
                if field.alias:
                    data.pop(field.alias, None)
        return data


class Vector2(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")


class Vector3(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")
    z: float = Field(alias="Z")


class Vector4(_ArchiveModel):
    x: float = Field(alias="X")
    y: float = Field(alias="Y")
    z: float = Field(alias="Z")
    w: float = Field(alias="W")


class Quaternion(Vector4):
    pass


class Color(_ArchiveModel):
    r: float = Field(alias="R")
    g: float = Field(alias="G")
    b: float = Field(alias="B")
    a: float = Field(alias="A")
```

Build an import set from mapped `TypeRef.Imports`; insert sorted dynamic standard-library imports between `from __future__` and enum imports. Keep Pydantic imports stable.

- [ ] **Step 5: Emit enums and ordinary models**

Implement these internal functions:

```go
func emitEnum(class *types.ClassInfo) (string, error)
func emitModel(class *types.ClassInfo, selected map[string]bool, registry *types.Registry, mapper *Mapper) (string, []string, error)
func modelBases(class *types.ClassInfo, selected map[string]bool, registry *types.Registry) []string
func serializableFields(class *types.ClassInfo) []pythonField
func fieldExpression(field pythonField, mapper *Mapper, class *types.ClassInfo) (string, []string, error)
```

Use this internal field representation so fields and readable properties share one path:

```go
type pythonField struct {
	Name                string
	CSType              string
	DefaultValue        *string
	JsonConverter       string
	JsonName            *string
	JsonNullHandling    string
	JsonDefaultHandling string
}
```

For fields, include public members or members tagged `JsonProperty`. For properties, require `HasGetter` in addition to that rule. `generateModels` builds a fully-qualified selected-class set and rejects duplicate exported class names because a single Python module cannot represent them unambiguously. `modelBases` preserves declared order and returns base names present in that selected set, skipping unresolved framework bases, enums, collection generics, and interfaces with no serializable members; use `_ArchiveModel` when none remain. Because `orderForEmission` puts every selected base first, emitted subclasses can safely use those names in their Python class expression. Emit `pass` when a model has no serializable members of its own.

Use `pythonEnumMember` for every enum attribute so Python keywords such as C#'s common `None` member become valid identifiers such as `None_`. Reject collisions after escaping (for example, source members `None` and `None_`) with an error naming the enum and both source members. Use `IntEnum` unless `class.JsonConverter == "StringEnumConverter"`; use `StrEnum` in that case and set each enum value to its original C# member name. For ordinary integer enums, track a `nextValue` counter: a blank parsed value uses the counter, an explicit value must parse with `strconv.ParseInt(value, 0, 64)`, and the counter advances to one beyond the emitted value. Return a contextual error for a non-numeric explicit value. This preserves the existing Go generator's auto-increment behavior.

For every model field:

- attribute name: `pythonIdentifier(member.Name)`;
- wire name: explicit `JsonName`, otherwise original C# member name;
- annotation: `Mapper.MapType`, except field-level `StringEnumConverter` forces `str`;
- when a field-level `StringEnumConverter` has a qualified enum default such as `Mode.None`, emit the original member wire name as a Python string literal (`"None"`) instead of an enum attribute;
- required expression: `Field(alias=<wire name>, json_schema_extra=<metadata>)`;
- defaulted expression: `Field(default=<mapped default>, alias=<wire name>, json_schema_extra=<metadata>)`.

Before emission, reject two serializable members that normalize to the same Python attribute name, with an error naming the class and both C# members.

Metadata is omitted when empty. Otherwise emit only these boolean keys in the fixed order shown; build an ordered slice of rendered entries and never range over a Go map:

```go
metadata := map[string]bool{
	"ba_omit_none": field.JsonNullHandling == "Ignore",
	"ba_omit_default": field.JsonDefaultHandling == "Ignore" || field.JsonDefaultHandling == "IgnoreAndPopulate",
}
```

Append `<Model>.model_rebuild()` for every emitted `_ArchiveModel` subclass after all declarations.

- [ ] **Step 6: Run core generator tests and syntax-check a generated fixture**

Add `os`, `os/exec`, and `path/filepath` to the test imports, then add a Go test that writes `models.py` to `t.TempDir()` and runs the available Python executable without importing Pydantic:

```go
func requirePythonSyntax(t *testing.T, source []byte) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("python executable is not available")
	}
	path := filepath.Join(t.TempDir(), "models.py")
	require.NoError(t, os.WriteFile(path, source, 0o600))
	cmd := exec.Command(python, "-m", "py_compile", path)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
}
```

Run:

```text
go test ./pkg/generator/python -run 'TestGenerator|TestPython' -count=1
```

Expected: all core generation tests pass; syntax compilation passes when `python` is available.

- [ ] **Step 7: Reviewer checkpoint**

Confirm output order is deterministic, nullable fields remain required unless they have a C# default, JSON aliases use original C# names, and generated source does not require Pydantic during syntax-only verification.

---

### Task 7: Port custom JSON converter heuristics to Python

**Files:**

- Create: `pkg/generator/python/special_converters.go`
- Modify: `pkg/generator/python/generator.go`
- Modify: `pkg/generator/python/generator_test.go`

**Interfaces:**

- Consumes: `ClassInfo.JsonConverter`, field converter names, `Mapper`, and registry subclass lookup.
- Produces: `emitSpecialClass`, `emitSpecialFieldMethods`, and deterministic Python code for all six registered converter behaviors.

- [ ] **Step 1: Write failing tests for every converter wire shape**

Add one table-driven test that generates models and asserts these exact structural fragments:

```go
func TestGeneratorEmitsSpecialConverters(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		classes    []*types.ClassInfo
		contains   []string
	}{
		{
			name: "kill log collection",
			classes: []*types.ClassInfo{{Name: "KillLogCollection", JsonConverter: "KillLogCollectionConverter"}},
			contains: []string{
				"class KillLogCollection(RootModel[list[KillLog]]):",
				"return [{\"Frame\": frame, \"EntityId\": {\"UniqueId\": int(key)}} for key, frame in value.items()]",
				"str(item.entity_id.unique_id): item.frame",
				"if item.entity_id is not None",
			},
		},
		{
			name: "vector field",
			classes: []*types.ClassInfo{{
				Name: "Holder",
				Fields: []types.FieldInfo{{Name: "Rotate", Type: "Vector3", Modifiers: []string{"public"}, JsonConverter: "VectorConverter"}},
			}},
			contains: []string{"def _validate_rotate", "return {\"X\": value[0], \"Y\": value[1], \"Z\": value[2]}", "return [value.x, value.y, value.z]"},
		},
		{
			name: "hex location field",
			classes: []*types.ClassInfo{
				{
					Name: "HexLocation",
					Fields: []types.FieldInfo{
						{Name: "X", Type: "int", Modifiers: []string{"public"}},
						{Name: "Y", Type: "int", Modifiers: []string{"public"}},
						{Name: "Z", Type: "int", Modifiers: []string{"public"}},
					},
				},
				{
					Name: "Holder",
					Fields: []types.FieldInfo{{Name: "Location", Type: "HexLocation", Modifiers: []string{"public"}, JsonConverter: "TBGHexLocationConverter"}},
				},
			},
			contains: []string{"def _validate_location", "parts = [part.strip() for part in value.split(\",\")]", "return f\"{value.x},{value.y},{value.z}\""},
		},
		{
			name: "json string field",
			classes: []*types.ClassInfo{{
				Name: "Holder",
				Fields: []types.FieldInfo{{Name: "Payload", Type: "Dictionary<string, int>", Modifiers: []string{"public"}, JsonConverter: "JsonStringConverter"}},
			}},
			contains: []string{"return json.loads(value) if isinstance(value, str) else value", "return json.dumps(payload, separators=(\",\", \":\"))"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := types.NewRegistry()
			for _, class := range tt.classes {
				require.NoError(t, registry.Register(class))
			}
			artifacts, err := New().Generate(tt.classes, registry)
			require.NoError(t, err)
			models := string(artifacts[0].Content)
			for _, fragment := range tt.contains {
				require.Contains(t, models, fragment)
			}
		})
	}
}
```

Add a separate TBG polymorphism fixture with the base and four direct subclasses. Assert discriminator cases `1` and `2` select `TBGBattleEncounterDB`, and `3`, `4`, `5` select their named subclasses.

- [ ] **Step 2: Run the special-converter tests and confirm they fail**

Run:

```text
go test ./pkg/generator/python -run 'TestGeneratorEmitsSpecialConverters|TestGeneratorEmitsTBGEncounterPolymorphism' -count=1
```

Expected: tests fail because classes/fields are emitted as ordinary models without validators, root models, or serializers.

- [ ] **Step 3: Define special-emission results and dispatch**

Create `pkg/generator/python/special_converters.go` with:

```go
package python

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arisu-archive/bluearchive-togo/pkg/converter/types"
)

type specialResult struct {
	Handled bool
	Code    string
	Imports []string
}

func emitSpecialClass(class *types.ClassInfo, selected map[string]bool, registry *types.Registry) (specialResult, error) {
	switch class.JsonConverter {
	case "KillLogCollectionConverter":
		return specialResult{Handled: true, Code: emitKillLogCollection(class.Name)}, nil
	case "TBGEncounterDBConverter":
		return specialResult{}, nil
	default:
		return specialResult{}, nil
	}
}

func emitSpecialFieldMethods(className string, field pythonField, mappedType string) (string, []string, error) {
	switch field.JsonConverter {
	case "", "StringEnumConverter", "TBGEncounterDBConverter":
		return "", nil, nil
	case "VectorConverter":
		return emitVectorField(className, field.Name, mappedType)
	case "TBGHexLocationConverter":
		return emitHexField(className, field.Name, mappedType)
	case "JsonStringConverter":
		return emitJSONStringField(className, field.Name), []string{"import json"}, nil
	default:
		return "", nil, fmt.Errorf("unsupported JsonConverter %q on %s.%s", field.JsonConverter, className, field.Name)
	}
}
```

Call `emitSpecialClass` before ordinary enum/model dispatch, passing the same fully-qualified selected-class set used by core generation. In `emitModel`, append methods from `emitSpecialFieldMethods` inside the class body after field declarations.

- [ ] **Step 4: Emit vector, hex, and JSON-string field validators/serializers**

Generate methods using `pythonIdentifier(fieldName)` for both the field reference and method suffix.

Vector rules:

- accept only `Vector2`, `Vector3`, and `Vector4`;
- before-validation accepts an existing model/dict unchanged or an exact-length list/tuple converted to uppercase alias keys;
- serialization returns a flat list of components;
- invalid target types return a Go generation error.

Hex rules:

- require mapped type `HexLocation`;
- before-validation accepts existing model/dict unchanged;
- a string must split into exactly three comma-separated values and is converted to `{"X": int(...), "Y": int(...), "Z": int(...)}`;
- serialization returns `"x,y,z"`.

JSON-string rules:

- before-validation calls `json.loads` only for string input;
- serialization calls `model_dump(by_alias=True)` for `BaseModel`, otherwise uses the value directly;
- serialization calls `json.dumps(payload, separators=(",", ":"))`.

Each field pair uses Pydantic decorators exactly as follows:

```python
    @field_validator("rotate", mode="before")
    @classmethod
    def _validate_rotate(cls, value):
        if isinstance(value, (list, tuple)) and len(value) == 3:
            return {"X": value[0], "Y": value[1], "Z": value[2]}
        return value

    @field_serializer("rotate")
    def _serialize_rotate(self, value: Vector3):
        return [value.x, value.y, value.z]
```

- [ ] **Step 5: Emit KillLogCollection as a RootModel**

`emitKillLogCollection` must generate:

```python
class KillLogCollection(RootModel[list[KillLog]]):
    @model_validator(mode="before")
    @classmethod
    def _from_wire(cls, value):
        if isinstance(value, dict):
            return [{"Frame": frame, "EntityId": {"UniqueId": int(key)}} for key, frame in value.items()]
        return value

    @model_serializer
    def _to_wire(self):
        return {
            str(item.entity_id.unique_id): item.frame
            for item in self.root
            if item.entity_id is not None
        }
```

Do not emit an ordinary model body for this class.

- [ ] **Step 6: Emit TBGEncounterDB polymorphism and JSON-string injection**

When a class has `JsonConverter == "TBGEncounterDBConverter"`:

1. Treat its `RewardUniqueIdByIndex` field/property as `JsonStringConverter` while emitting that class, without mutating the shared `ClassInfo`.
2. Find direct subclasses by scanning `registry.GetAllClasses()` for a matching base name and retain only subclasses present in the selected-class set passed to generation.
3. Sort subclasses by name.
4. After all models, emit this RootModel with only subclasses present in the registry:

```python
class TBGEncounterDBPoly(RootModel[TBGBattleEncounterDB | TBGRandomEncounterDB | TBGFacilityEncounterDB | TBGTreasureBoxEncounterDB]):
    @model_validator(mode="before")
    @classmethod
    def _dispatch(cls, value):
        if isinstance(value, BaseModel):
            return value
        if not isinstance(value, dict):
            raise ValueError("TBGEncounterDBPoly expects an object")
        model_type = {
            1: TBGBattleEncounterDB,
            2: TBGBattleEncounterDB,
            3: TBGRandomEncounterDB,
            4: TBGFacilityEncounterDB,
            5: TBGTreasureBoxEncounterDB,
        }.get(value.get("type"))
        if model_type is None:
            raise ValueError(f"TBGEncounterDBPoly: unknown type {value.get('type')!r}")
        return model_type.model_validate(value)

    @model_serializer
    def _to_wire(self):
        return self.root.model_dump(by_alias=True)
```

If no direct subclasses are available, omit the wrapper. If a field uses `TBGEncounterDBConverter` and the wrapper was omitted, return a generation error naming the class and field. Otherwise map that field to `TBGEncounterDBPoly`.

- [ ] **Step 7: Run all Python generator tests and syntax checks**

Run:

```text
go test ./pkg/generator/python -count=1
```

Expected: all ordinary and custom converter tests pass, deterministic re-generation produces identical bytes, and Python syntax compilation passes when Python is available.

- [ ] **Step 8: Reviewer checkpoint**

Compare each Python wire shape against its corresponding file under `pkg/converter/jsonconv`. Confirm no Python handler embeds Go code or mutates the shared registry/class graph.

---

### Task 8: Complete end-to-end target behavior, documentation, and verification

**Files:**

- Modify: `pkg/converter/converter.go`
- Modify: `pkg/converter/converter_test.go`
- Modify: `internal/command/convert/convert_test.go`
- Modify: `README.md:1-220`

**Interfaces:**

- Consumes: the completed target parser, backend orchestration, writer, Go adapter, and Python generator.
- Produces: user-facing CLI behavior, documented examples, and full regression evidence.

- [ ] **Step 1: Wire target-specific resolution and concrete backends into the converter**

In `pkg/converter/converter.go`, keep `pkg/generator` imported for `DerivePackageName`, add imports for `pkg/converter/backend` and `pkg/generator/python`, and replace the direct Go-generation path with target-specific job construction, in-memory generation, and one validated batch write. Every job reuses the already-parsed registry; only dependency resolution differs because namespace mappings are a Go-only option:

```go
func (c *Converter) buildGenerationJobs(registry *types.Registry) ([]generationJob, error) {
	result := make([]generationJob, 0, len(c.targets))
	for _, target := range c.targets {
		var targetBackend backend.Backend
		var resolutionMappings map[string]string
		switch target {
		case TargetGo:
			packageName := c.derivePackageName()
			c.logger.Infof("Using Go package name: %s", packageName)
			targetBackend = backend.NewGo(backend.GoConfig{
				PackageName:       packageName,
				NamespaceMappings: c.namespaceMappings,
				ImportAliases:     c.importAliases,
				OmitEmpty:         c.omitEmpty,
				OmitZero:          c.omitZero,
			})
			resolutionMappings = c.namespaceMappings
		case TargetPython:
			targetBackend = python.New()
		default:
			return nil, fmt.Errorf("unknown target %q", target)
		}

		resolver := types.NewResolver(registry, resolutionMappings, c.logger)
		classes, err := resolver.ResolveClasses(c.namespaceFilter)
		if err != nil {
			return nil, fmt.Errorf("resolve %s classes: %w", target, err)
		}
		c.logger.Infof("Selected %d classes for %s output", len(classes), target)
		result = append(result, generationJob{backend: targetBackend, classes: classes})
	}
	return result, nil
}

func (c *Converter) derivePackageName() string {
	return generator.DerivePackageName("", c.outputDir)
}
```

After parsing into the shared registry in `Convert`, replace the existing shared resolution block and `generateCode` call with:

```go
jobs, err := c.buildGenerationJobs(registry)
if err != nil {
	return fmt.Errorf("backend setup failed: %w", err)
}
artifacts, err := c.generateArtifacts(registry, jobs)
if err != nil {
	return fmt.Errorf("code generation failed: %w", err)
}
if err := writer.NewWriter(c.outputDir).WriteArtifacts(artifacts); err != nil {
	return fmt.Errorf("artifact writing failed: %w", err)
}
```

Delete the now-unused `generateCode` method; retain `strings` because programmatic target validation still uses it. Retain the existing parse flow and update success logging to report artifact and target counts. Do not call `EnsureOutputDir` separately because `WriteArtifacts` creates each validated artifact's parent directory after validating the entire batch.

- [ ] **Step 2: Add end-to-end converter fixtures**

In `pkg/converter/converter_test.go`, write a minimal C# file into `t.TempDir()`:

```go
const accountCSharp = `
namespace MX.NetworkProtocol
{
    public enum Mode { None = 0, Active = 1 }
    public class AccountInfo
    {
        public long UserId { get; set; }
        public string Nickname { get; set; }
        public Mode Mode { get; set; }
    }
}`
```

Add three conversions:

1. default/Go-only with `WithModulePath("example/generated")`, asserting `unity_types.go`, `mx_types.go`, and `AccountInfo.go` directly below output;
2. Python-only with `WithTargets(TargetPython)`, asserting `models.py` and `__init__.py` directly below output and no Go helper;
3. both targets with `WithTargets(TargetGo, TargetPython)` and a module path, asserting `go/AccountInfo.go`, `python/models.py`, and neither target's files at the root.

Read representative output and assert Go contains `UserId int64`, while Python contains `user_id: int = Field(alias="UserId")`.

Add a fourth combined-target fixture with a root class in namespace `MX.Root` referring to a class in `MX.External`, and pass `WithNamespaceMappings(map[string]string{"MX.External": "example/external"})`. Assert the mapped dependency is omitted from the Go target, emitted in the Python target, and the root class is emitted in both. This locks in the Go-only scope of namespace mappings while proving both jobs share one parsed registry.

- [ ] **Step 3: Run end-to-end tests**

Run:

```text
go test ./pkg/converter -run 'TestConverter.*Target' -count=1
```

Expected: all three layouts, the mapped-dependency behavior, and representative outputs pass. Any compiler or test failure must be traced to a specific planned interface or behavior before changing implementation; expanding feature scope requires a revised plan and approval.

- [ ] **Step 4: Update README identity, features, usage, and architecture**

Use the `awesome-readme` skill before modifying `README.md`, then make these concrete content changes:

- Title/lead: describe a C# model converter with Go and Python targets while retaining the `bluearchive-togo` name.
- Features: add Pydantic v2 generation and single-pass multi-target generation.
- Basic Go example: add `--target go` but state it is optional because Go is the default.
- Python example:

```text
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_python \
  --namespace "MX.NetworkProtocol" \
  --target python
```

- Combined example:

```text
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol" \
  --target go,python
```

- Options table: make `--module` conditionally required for Go and add `--target`.
- Output-layout section: document root layout for one target and `go/`/`python/` for two.
- Python type-mapping table copied from the approved spec.
- Python requirements: Python 3.11+ and Pydantic v2 for consumers; the converter does not install either.
- Architecture diagram: replace the single Go generator branch with Go and Python backend branches converging on artifact writing.
- Limitations: retain the existing no-method-body/runtime-semantics limitations.

- [ ] **Step 5: Format all changed Go files**

Run:

```text
gofmt -w internal/command/convert/convert.go internal/command/convert/convert_test.go pkg/converter/options.go pkg/converter/converter.go pkg/converter/converter_test.go pkg/converter/backend/backend.go pkg/converter/backend/go.go pkg/converter/backend/go_test.go pkg/writer/writer.go pkg/writer/writer_test.go pkg/generator/python/generator.go pkg/generator/python/mapper.go pkg/generator/python/naming.go pkg/generator/python/special_converters.go pkg/generator/python/generator_test.go
```

Expected: command exits successfully and changes only formatting in the listed Go files.

- [ ] **Step 6: Run the full Go test suite**

Run:

```text
go test ./... -count=1
```

Expected: exit code 0 with no failing packages.

- [ ] **Step 7: Run static analysis**

Run:

```text
go vet ./...
```

Expected: exit code 0 with no diagnostics.

- [ ] **Step 8: Generate and compile a representative Python package**

Use a temporary directory, run the built CLI against the `accountCSharp` fixture with `--target python`, and run:

```text
python -m py_compile <temporary-output>/models.py <temporary-output>/__init__.py
```

Expected: exit code 0. This checks syntax without importing Pydantic and without installing dependencies.

- [ ] **Step 9: Run optional Pydantic runtime verification only when already installed**

Check availability without installation:

```text
python -c "import pydantic; print(pydantic.__version__)"
```

If it succeeds with major version 2, import the generated package and validate/dump the representative account model. If it fails or reports another major version, record runtime verification as skipped; do not install or upgrade anything.

- [ ] **Step 10: Reviewer checkpoint**

Review the full implementation against every section of the spec. Record exact outputs for `go test ./... -count=1`, `go vet ./...`, Python syntax compilation, and the optional Pydantic check. Do not claim runtime compatibility when the optional check was skipped.

---

## Spec Coverage Matrix

| Spec requirement | Implementing task |
| --- | --- |
| Generic backend/artifact boundary | Tasks 1-2 |
| Existing Go compatibility | Tasks 2, 4, 8 |
| Target parsing and conditional module requirement | Task 3 |
| Single parse and all-before-write generation | Task 4 |
| Go-only namespace mappings with target-specific class resolution | Tasks 4 and 8 |
| Python naming/type/default mapping | Task 5 |
| Pydantic models, aliases, null/default behavior | Task 6 |
| All registered custom converters | Task 7 |
| Path safety | Task 1 |
| Single and combined output layouts | Tasks 4 and 8 |
| Documentation | Task 8 |
| Full tests, vet, and Python syntax verification | Task 8 |

## Execution Notes

- Execute tasks in order; each task consumes interfaces created by earlier tasks.
- Run each failing test before writing its implementation, then run it again after the minimal implementation.
- Stop at every reviewer checkpoint.
- Do not create commits, branches, worktrees, staging changes, or other VCS mutations unless the external VCS policy becomes available and the user separately authorizes the exact action.
- If implementation needs a file not listed in this plan, stop and obtain approval for a revised plan version before creating or editing it.

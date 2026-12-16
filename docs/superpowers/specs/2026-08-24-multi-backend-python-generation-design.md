# Multi-Backend C# Model Generation

Date: 2026-08-24
Status: Draft for user review

## Purpose

Extend `bluearchive-togo` so one parse of decompiled C# data models can generate the existing Go output, Pydantic v2 Python models, or both. The implementation remains written in Go and continues to use tree-sitter for tolerant, heuristic C# extraction.

The change must preserve existing Go output and CLI behavior when no target is specified.

## Goals

- Add `go` and `python` output targets behind a common backend boundary.
- Parse and register C# classes once per conversion.
- Preserve the existing namespace filtering and referenced-type discovery.
- Generate importable Pydantic v2 Python source with JSON aliases and the existing Blue Archive converter heuristics.
- Permit a single invocation to generate both targets without filename collisions.
- Keep output writes constrained to validated relative artifact paths beneath the configured output directory.
- Preserve existing Go output byte-for-byte for the same input and options.

## Non-Goals

- Converting C# method bodies, delegates, events, or runtime behavior.
- Replacing tree-sitter with Roslyn.
- Generating a complete Python package distribution, lockfile, or virtual environment.
- Installing Python or Pydantic on the user's machine.
- Refactoring unrelated parser and generator behavior.
- Renaming the repository or existing `ba-togo` executable in this change.

## User-Facing Behavior

The `convert` command gains a repeatable/string-slice target option:

```text
--target go
--target python
--target go,python
```

Rules:

- Omitting `--target` is equivalent to `--target go`.
- Repeating a target is harmless; targets are normalized and deduplicated.
- Unknown or empty targets fail before parsing input files.
- `--module`, namespace import mappings, import aliases, `--omit-empty`, and `--omit-zero` remain Go-backend settings.
- `--module` is required only when Go is selected. This corrects the current behavior where it is required by the CLI but is not consumed by generation.
- With only Go selected, files retain the current layout directly beneath `--output`.
- With only Python selected, `models.py` and `__init__.py` are written directly beneath `--output`.
- With both selected, Go artifacts are written beneath `<output>/go/` and Python artifacts beneath `<output>/python/`.

## Architecture

```text
CLI options
    |
    v
C# parser -> ClassInfo registry -> namespace/reference resolution
                                      |
                                      v
                              selected backend(s)
                                /           \
                         Go backend     Python backend
                              |              |
                              +---- Artifact[]
                                      |
                                      v
                               validated writer
```

### Shared frontend

`pkg/parser` and `pkg/converter/types` remain the source frontend and intermediate representation. `ClassInfo`, `FieldInfo`, `PropertyInfo`, enum values, C# type strings, JSON annotation metadata, and source modifiers remain target-neutral inputs to backends.

The initial implementation will retain the parser's existing flattened nested-type names to preserve Go compatibility. Preserving an explicit parent/child nesting relationship is deferred until a target requires nested declarations.

### Backend contract

`pkg/converter/backend/backend.go` defines the target boundary:

```go
type Artifact struct {
    Path    string
    Content []byte
}

type Backend interface {
    Name() string
    Generate(classes []*types.ClassInfo, registry *types.Registry) ([]Artifact, error)
}
```

Backends receive the already-selected classes and registry. They own target type mapping, naming, imports, file assembly, helper declarations, and target-specific interpretations of C# serialization annotations.

Generation is program-level rather than class-level so a backend can safely handle forward references, shared helpers, polymorphic models, and output-file layout.

### Go backend

`pkg/converter/backend/go.go` adapts the existing `pkg/generator`, `types.Mapper`, Unity/MX helpers, and `jsonconv` handlers to the backend interface. It returns the same helper and per-class filenames currently written by `Converter.generateCode`.

The adapter is intentionally thin. Existing Go generator packages remain in place during this change to avoid a high-risk file move with no user-visible benefit.

### Python backend

`pkg/generator/python` generates a single `models.py` module plus a minimal `__init__.py` that re-exports generated model names. A single module avoids circular imports between mutually-referencing C# types.

Generated source uses:

- `from __future__ import annotations`
- `enum.IntEnum` or `enum.StrEnum` for enums
- Pydantic v2 `BaseModel`, `ConfigDict`, `Field`, validators, and serializers as needed
- standard `datetime`, `timedelta`, and typing/container syntax
- deterministic sorting of imports and declarations

Each generated model uses a shared configuration that accepts field names as well as JSON aliases. C# member names remain the default JSON wire names unless an explicit `JsonProperty` name is present. Python attribute names use deterministic snake_case conversion, with a `Field(alias=...)` whenever the Python name differs from the wire name.

## Python Type Mapping

| C# input | Python output |
| --- | --- |
| signed/unsigned integral types | `int` |
| `float`, `double`, `decimal` | `float` |
| `bool` | `bool` |
| `string`, `char` | `str` |
| `object` | `Any` |
| `DateTime` | `datetime` |
| `TimeSpan` | `timedelta` |
| `T?`, `Nullable<T>` | `T | None` |
| arrays and list-like generics | `list[T]` |
| dictionaries | `dict[K, V]` |
| `KeyValuePair<K,V>` | `tuple[K, V]` |
| tuple types | `tuple[T1, T2, ...]` |
| `TypedJsonWrapper<T>` | `T` |
| custom classes/enums | generated model/enum name |
| Unity vector/color types | generated shared Pydantic helper models |

Python does not encode fixed integer widths in its runtime type system. Width-specific validation is outside the first implementation.

## Defaults and Serialization

- Required C# members without a default are emitted as required Pydantic fields.
- Nullable members without an explicit default use `T | None` but remain required, preserving the difference between nullable and omitted.
- Explicit C# `[DefaultValue(...)]` values are converted to Python literals when supported.
- `JsonProperty(PropertyName=...)` becomes a Pydantic alias.
- `NullValueHandling.Ignore` removes a field during serialization when its value is `None`; `Include` retains it.
- `DefaultValueHandling.Ignore` removes a field during serialization when its value equals its declared default.
- `DefaultValueHandling.Populate` applies the declared default when the input key is absent.
- `DefaultValueHandling.IgnoreAndPopulate` combines those two behaviors.
- Generated models inherit a small emitted base model whose wrap serializer applies these per-field rules from metadata attached to each `Field`.
- Exact Go-only `omitempty` and `omitzero` behavior is not copied into Python. Those flags remain Go backend options.
- Unsupported defaults or converter arguments produce errors naming the C# class and member; they are not silently discarded.

## Custom Converter Heuristics

The Python backend implements equivalents for all handlers currently registered by `pkg/converter/jsonconv`:

- `StringEnumConverter`: string-valued Python enum behavior.
- `KillLogCollectionConverter`: model the wire-format keyed collection rather than a normal class body.
- `VectorConverter`: validate/serialize the converter's compact vector representation while exposing typed vector data.
- `TBGHexLocationConverter`: provide its specialized location wire conversion.
- `JsonStringConverter`: validate JSON stored inside a JSON string and serialize back to a string.
- `TBGEncounterDBConverter`: generate a discriminated/polymorphic representation covering reachable subclasses.

Converter detection remains based on the short converter names already recorded by the parser. Python handlers live in `pkg/generator/python/special_converters.go`; they do not reuse emitted Go snippets. Golden fixtures for each handler use the same representative wire shapes exercised by the existing Go handler tests.

The existing dependency-expansion hook for `TBGEncounterDBConverter` remains unchanged in this implementation and is treated as shared source reachability, because both targets need the same subclasses. Replacing the package-global hook is explicitly outside this change.

## Artifact Writing and Path Safety

The writer accepts backend artifacts instead of target-specific filenames. Before writing it:

1. rejects empty paths;
2. rejects absolute paths;
3. cleans the relative path;
4. rejects `..` traversal or paths that resolve outside the configured output directory;
5. creates only the required parent directory beneath the output root;
6. reports the artifact path in write errors.

Backends cannot write files directly.

The existing `Writer.WriteFile` method remains available for compatibility; the converter uses the new validated artifact-batch method.

## Error Handling

- CLI validation errors identify the invalid target or missing target-specific option.
- Parser and registry errors retain their current context.
- Backend errors are wrapped with the target name.
- Python mapping errors include class, member, and original C# type.
- Multi-target generation stops before writing if any backend fails to generate its artifact set. This avoids knowingly producing only half of a requested conversion.
- Artifact-path validation happens before any artifact is written.

Atomic replacement of an existing output tree is not part of this change; existing writer overwrite behavior remains.

## Compatibility

- Existing invocations with no `--target` continue generating Go.
- Existing Go filenames, helper files, type mapping, and generator heuristics remain unchanged.
- Public Go generator APIs remain available.
- No dependency is added to the Go module for Pydantic; Pydantic is a dependency of generated Python consumers, not of the converter binary.
- The README will document that generated Python requires Python 3.11 or newer and Pydantic v2.

## Implementation Files

Existing files to modify:

- `internal/command/convert/convert.go`
- `pkg/converter/options.go`
- `pkg/converter/converter.go`
- `pkg/writer/writer.go`
- `README.md`

New files:

- `pkg/converter/backend/backend.go`
- `pkg/converter/backend/go.go`
- `pkg/generator/python/generator.go`
- `pkg/generator/python/mapper.go`
- `pkg/generator/python/naming.go`
- `pkg/generator/python/special_converters.go`
- `pkg/generator/python/generator_test.go`
- `pkg/converter/backend/go_test.go`
- `pkg/converter/converter_test.go`
- `internal/command/convert/convert_test.go`
- `pkg/writer/writer_test.go`

No existing files are deleted or moved.

## Testing

### Go regression coverage

- Run the existing suite unchanged before and after implementation.
- Assert default target selection still produces the current Go artifact names and representative content.
- Assert Go-only output remains directly beneath the configured output directory.

### Backend and CLI coverage

- Validate target normalization, deduplication, unknown-target rejection, and conditional `--module` requirements.
- Verify Python-only and combined output layouts.
- Verify generation is completed for all selected backends before any artifact is written.
- Verify writer rejection of absolute paths and traversal.

### Python golden coverage

- Primitive and nullable fields.
- Collections, dictionaries, tuples, and custom references.
- Integer and string enums.
- JSON aliases and explicit defaults.
- Each supported custom converter heuristic.
- Cross-references and polymorphic subclasses.
- Deterministic declaration and import ordering.

Generated `models.py` is parsed with Python's compiler as a syntax check. If Pydantic v2 is already available, runtime tests also import representative generated modules and exercise JSON validation/serialization. Verification must not install dependencies or change machine configuration.

### Verification commands

```text
go test ./...
go vet ./...
python -m py_compile <generated models.py>
```

## Rollout

1. Introduce the backend/artifact boundary and adapt Go without changing behavior.
2. Add target parsing and output layout tests.
3. Implement Python type mapping and ordinary Pydantic models.
4. Port custom converter heuristics with focused golden tests.
5. Add writer path validation and end-to-end converter tests.
6. Update documentation and run full verification.

The feature is complete when existing Go tests pass, target selection works as documented, representative Python output compiles, all named custom converter heuristics have coverage, and no unrequested repository or machine state is changed.

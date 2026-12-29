# Architecture

`bluearchive-togo` is a CLI tool that parses decompiled C# types and generates deterministic Go JSON models, Go MemoryPack DAOs, and Python Pydantic models. All application packages live under `internal/` in a strict, acyclic 10-package hierarchy.

## Package layers

```text
cmd/ba-togo (main.Version, signal.NotifyContext, exit 0/1)
     |
     v
internal/cli (Cobra root + convert commands, logrus -v/-j, panic guard)
     |
     v
internal/convert (pipeline orchestration, target catalog, context cancellation)
  |--> internal/parser     (sole CGO package: tree-sitter C# AST extraction)
  |--> internal/resolve    (dependency closure & root/namespace selection)
  |--> internal/schema     (normalized Declaration/Member + JSON/MemoryPack rules)
  |--> internal/golang     (go & go-memorypack code generators)
  |--> internal/python     (python/Pydantic code generator)
  |--> internal/artifact   (Artifact model & path-safe batch writer)
        ^
internal/memorypack (read-only Index: unmanaged, opaque, formatter, diffable order)
        |
        v
internal/csharp (ClassInfo, Scope, Registry, TypeExpr, Literal, builtins)
```

## Dependency boundaries

- **Pure standard-library leaves**: `internal/csharp` and `internal/artifact` depend only on the Go standard library.
- **Single CGO boundary**: `internal/parser` is the only package that imports `github.com/smacker/go-tree-sitter`. All downstream packages operate on pure Go `internal/csharp` metadata.
- **Single-authority MemoryPack index**: `internal/memorypack.Index` computes unmanaged struct classification, opaque abstract/interface detection, and custom formatter attribute discovery once per registry and exposes read-only queries to `internal/resolve` and `internal/schema`. The transitional `diffable_order.go` heuristic is isolated in its own file so it can be removed independently once all dumps restore lexical getter order.
- **Generators**: `internal/golang` and `internal/python` depend only on `internal/schema`, `internal/csharp`, and `internal/artifact`.
- **Logging**: Structured logging uses `github.com/sirupsen/logrus` with `--verbose` (`-v`) and `--json` (`-j`) CLI flags preserved.

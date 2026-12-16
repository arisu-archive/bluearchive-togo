# Blue Archive TOGO — C# to Go and Python Model Converter

![Global Version](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fba.pokeguy.dev%2Fcom.nexon.bluearchive%2Fversion.txt&query=%24&prefix=v&style=for-the-badge&logo=nexon&label=Global&color=0099ff) ![Japan Version](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fba.pokeguy.dev%2Fcom.YostarJP.BlueArchive%2Fversion.txt&query=%24&prefix=v&style=for-the-badge&logo=googleplay&label=Yostar&color=7d3cc8)

[![Go Version](https://img.shields.io/github/go-mod/go-version/arisu-archive/bluearchive-togo?style=for-the-badge)](go.mod)
[![Build Status](https://img.shields.io/github/actions/workflow/status/arisu-archive/bluearchive-togo/ci.yml?style=for-the-badge)](https://github.com/arisu-archive/bluearchive-togo/actions)
[![Coverage Status](https://img.shields.io/codecov/c/github/arisu-archive/bluearchive-togo?style=for-the-badge)](https://codecov.io/gh/arisu-archive/bluearchive-togo)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=for-the-badge)](LICENSE)

Blue Archive TOGO is a command-line tool that converts decompiled C# data models into Go source or Pydantic v2 Python models. It uses tree-sitter and project-specific heuristics to preserve model relationships and JSON wire shapes.

## Contents

- [Features](#features)
- [Installation](#installation)
- [Usage](#usage)
- [Output layout](#output-layout)
- [Type mappings](#type-mappings)
- [How it works](#how-it-works)
- [Development](#development)
- [Limitations](#limitations)
- [License](#license)

## Features

- Generates Go structs or Pydantic v2 Python models from the same C# input.
- Parses once when generating both targets, then writes target-specific artifacts as one validated batch.
- Preserves references, interfaces, inheritance, enums, JSON aliases, and supported converter wire formats.
- Recursively processes directories of decompiled C# files.
- Supports Go namespace mappings, import aliases, and JSON tag options.
- Produces deterministic Python modules for Python 3.11 or newer.

## Installation

### From Source

```bash
git clone https://github.com/arisu-archive/bluearchive-togo
cd bluearchive-togo
go build -o ba-togo ./cmd/ba-togo
```

### Go Install

```bash
go install github.com/arisu-archive/bluearchive-togo/cmd/ba-togo@latest
```

### Pre-built Binaries

Download the latest release from the [Releases page](https://github.com/arisu-archive/bluearchive-togo/releases).

## Usage

### Go output

Generate Go source with an explicit target:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_go \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol" \
  --target go
```

The `--target go` argument is optional because Go is the default target. Go output requires `--module`.

### Python output

Generate a Pydantic package directly below the output directory:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_python \
  --namespace "MX.NetworkProtocol" \
  --target python
```

Generated Python requires Python 3.11 or newer and Pydantic v2 at consumption time. The converter does not install Python or Pydantic.

### Combined output

Generate both targets from one parse:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol" \
  --target go,python
```

Targets can also be repeated, such as `--target go --target python`. Repeated targets are deduplicated.

### Go namespace mappings

Map a C# namespace to an external Go import path, optionally with an import alias:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_go \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol" \
  --map "MX.Data=github.com/myuser/myproject/data" \
  --map "MX.Core=coremodels:github.com/myuser/myproject/core"
```

Namespace mappings, import aliases, `--omit-empty`, and `--omit-zero` affect only Go output. Python resolution still includes reachable mapped C# models.

### Command-line options

| Flag | Short | Description | Required |
| --- | --- | --- | --- |
| `--input` | `-i` | Decompiled C# file or directory | Yes |
| `--output` | `-o` | Destination directory | Yes |
| `--namespace` | `-n` | Exact namespace or a prefix ending in `.*` | Yes |
| `--target` | | `go`, `python`, or a comma-separated/repeated combination; defaults to `go` | No |
| `--module` | `-m` | Go module base path | When Go is selected |
| `--map` | | Go mapping in `Namespace=importPath` or `Namespace=alias:importPath` form; repeatable | No |
| `--omit-empty` | | Add `omitempty` to generated Go JSON tags | No |
| `--omit-zero` | | Add `omitzero` to generated Go JSON tags | No |

## Output layout

With one selected target, artifacts are written directly below `--output`:

```text
generated_go/
├── unity_types.go
├── mx_types.go
└── AccountInfo.go

generated_python/
├── __init__.py
└── models.py
```

With both targets, separate target directories prevent filename collisions:

```text
generated/
├── go/
│   ├── unity_types.go
│   ├── mx_types.go
│   └── AccountInfo.go
└── python/
    ├── __init__.py
    └── models.py
```

## Type mappings

### Python

| C# input | Python output |
| --- | --- |
| Signed and unsigned integral types | `int` |
| `float`, `double`, `decimal` | `float` |
| `bool` | `bool` |
| `string`, `char` | `str` |
| `object` | `Any` |
| `DateTime` | `datetime` |
| `TimeSpan` | `timedelta` |
| `T?`, `Nullable<T>` | `T \| None` |
| Arrays and list-like generics | `list[T]` |
| Dictionaries | `dict[K, V]` |
| `KeyValuePair<K,V>` | `tuple[K, V]` |
| Tuple types | `tuple[T1, T2, ...]` |
| `TypedJsonWrapper<T>` | `T` |
| Custom classes and enums | Generated model or enum name |
| Unity vector and color types | Generated shared Pydantic helper models |

Python integers do not preserve C# fixed-width constraints.

### Go

| C# input | Go output |
| --- | --- |
| `int`, `Int32` | `int32` |
| `long`, `Int64` | `int64` |
| `string` | `string` |
| `bool` | `bool` |
| `float` | `float32` |
| `double` | `float64` |
| `DateTime` | `MxTime` |
| `TimeSpan` | `time.Duration` |
| `List<T>` | `[]T` |
| `Dictionary<K,V>` | `*mapx.OrderedMap[K, V]` |
| `T?` | `*T` |

## How it works

The parser builds one shared registry of C# classes. Each selected target resolves the models it needs, its backend generates artifacts in memory, and the writer validates the complete artifact batch before creating files.

```mermaid
flowchart LR
    A[CLI options] --> B[C# parser]
    B --> C[Shared class registry]
    C --> D[Go resolution with namespace mappings]
    C --> E[Python resolution without Go mappings]
    D --> F[Go backend]
    E --> G[Python backend]
    F --> H[Artifact batch]
    G --> H
    H --> I[Path validation and file output]
```

Go namespace mappings deliberately exclude mapped dependencies from Go generation because they are imported from the configured package. Python has no external import mapping, so its resolution includes the reachable model in `models.py`.

## Development

Development requires Go 1.24.3 or newer. Build and verify the CLI with:

```bash
go build -o ba-togo ./cmd/ba-togo
go test ./...
go vet ./...
```

## Limitations

Blue Archive TOGO is designed for data structure conversion and has the following limitations:

- Does not convert method bodies or application logic.
- Does not preserve C# runtime semantics.
- Supports common generic model shapes rather than arbitrary generic behavior.
- Does not convert delegates or events; only supported serialization attributes affect output.
- Requires C# source in a form that tree-sitter can parse and the converter heuristics can recognize.
- Is intended for data models and DTOs, not full application translation.

## Contributing

Contributions are welcome. Before opening a pull request:

1. Add focused tests for behavior changes.
2. Run `gofmt` on changed Go files.
3. Run `go test ./...` and `go vet ./...`.

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Acknowledgments

- [tree-sitter](https://tree-sitter.github.io/) for powerful parsing infrastructure
- [tree-sitter-c-sharp](https://github.com/tree-sitter/tree-sitter-c-sharp) for C# grammar
- [Cobra](https://github.com/spf13/cobra) for CLI framework
- Blue Archive community for inspiration and support

---

**Disclaimer**: This tool is designed for converting decompiled C# data structures. Conversion accuracy depends on the quality of the decompiled source code. Method bodies and runtime behavior are not preserved.

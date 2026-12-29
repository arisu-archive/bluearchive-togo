<div align="center">

<h1>Blue Archive TOGO</h1>

<p>Convert decompiled C# models into deterministic Go JSON structs, strongly-typed Go MemoryPack DAOs, and Pydantic v2 Python models.</p>

<p>
  <img alt="Global Version" src="https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fba.pokeguy.dev%2Fcom.nexon.bluearchive%2Fversion.txt&query=%24&prefix=v&style=for-the-badge&logo=nexon&label=Global&color=0099ff" />
  <img alt="Japan Version" src="https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fba.pokeguy.dev%2Fcom.YostarJP.BlueArchive%2Fversion.txt&query=%24&prefix=v&style=for-the-badge&logo=googleplay&label=Yostar&color=7d3cc8" />
  <a href="go.mod"><img alt="Go Version" src="https://img.shields.io/github/go-mod/go-version/arisu-archive/bluearchive-togo?style=for-the-badge" /></a>
  <a href="https://github.com/arisu-archive/bluearchive-togo/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/arisu-archive/bluearchive-togo/ci.yml?branch=master&style=for-the-badge&label=CI" /></a>
  <a href="https://github.com/arisu-archive/bluearchive-togo/releases"><img alt="Release" src="https://img.shields.io/github/v/release/arisu-archive/bluearchive-togo?style=for-the-badge" /></a>
  <a href="LICENSE"><img alt="License: GPL-2.0" src="https://img.shields.io/badge/License-GPL--2.0-blue.svg?style=for-the-badge" /></a>
</p>

<p>
  <a href="#quick-start">Quick start</a> ·
  <a href="#usage">Usage</a> ·
  <a href="#options">Options</a> ·
  <a href="#output-layout">Output layout</a> ·
  <a href="#development">Development</a> ·
  <a href="#license">License</a>
</p>

</div>

Blue Archive TOGO (`ba-togo`) parses decompiled C# source files with tree-sitter and emits ready-to-use Go JSON models, Go [MemoryPack](https://github.com/arisu-archive/memorypack-go) DAOs, or Python Pydantic v2 models while preserving references, inheritance, enums, and wire layouts.

## Quick start

Build `ba-togo` (requires Go and a C compiler for CGO) and write generated outputs into a temporary directory outside the repository tree:

```bash
work="$(mktemp -d /tmp/ba-togo-quickstart.XXXXXX)"
go build -o "$work/ba-togo" ./cmd/ba-togo

cat <<'EOF' > "$work/models.cs"
namespace MX.NetworkProtocol
{
    public class ResponsePacket
    {
        public long ServerNotification { get; set; }
    }

    public enum Mode
    {
        None = 0,
        Active = 1
    }

    public class AccountInfo
    {
        public long UserId { get; set; }
        public string Nickname { get; set; }
        public Mode Mode { get; set; }
    }
}
EOF

# Generate Go JSON and Python Pydantic models from a namespace
"$work/ba-togo" convert \
  --input "$work/models.cs" \
  --output "$work/out-models" \
  --module github.com/example/models \
  --namespace MX.NetworkProtocol \
  --target go,python

# Generate Go MemoryPack DAOs from a root type closure
"$work/ba-togo" convert \
  --input cmd/ba-togo/testdata/battle_dao.cs \
  --output "$work/out-memorypack" \
  --module github.com/example/models \
  --roots MX.GameData.DAO.Battle.SampleEffectDAO \
  --target go-memorypack
```

Verified output for the first command (compiles cleanly as a standalone Go package):

```text
$work/out-models/
├── go/
│   ├── AccountInfo.go
│   ├── Mode.go
│   ├── ResponsePacket.go
│   ├── mx_types.go
│   └── unity_types.go
└── python/
    ├── __init__.py
    └── models.py
```

And for the `go-memorypack` command:

```text
$work/out-memorypack/
├── SampleEffectDAO.go
├── SampleHitDAO.go
├── SampleStat.go
├── decode.go
├── unions.go
└── unity_types.go
```

## Highlights

- **Three backends from a single parse**: Emit `go`, `go-memorypack`, and `python` outputs in one command; repeated or comma-separated `--target` values are deduplicated.
- **Namespace or root-closure selection**: Convert everything under `--namespace` (exact or `Prefix.*`) or trace only the transitive dependency closure starting from fully-qualified `--roots`.
- **Strongly-typed Go MemoryPack DAOs**: Targets [`github.com/arisu-archive/memorypack-go/v2`](https://github.com/arisu-archive/memorypack-go), supporting `[MemoryPackable]` classes/structs/unions (`unions.go`), unmanaged structs with private fields and physical layout padding, opaque abstract/interface collection markers, and typed `decode.go` entrypoints with trailing-byte and finite-float checks.
- **Deterministic Pydantic v2 output**: Generates Python 3.11+ / Pydantic v2 `models.py` and `__init__.py` with built-in support for project-specific JSON converters.
- **Go package controls**: Map C# namespaces to external Go imports with optional import aliases (`--map`), and add `omitempty` or `omitzero` JSON struct tags (`--omit-empty`, `--omit-zero`) on `go` output.
- **Validated writes and clean cancellation**: Validates every output path before writing files and cancels cleanly on `SIGINT`/`SIGTERM` without leaving partial artifacts on disk.

## Installation

### Pre-built binaries

Download `ba-togo-linux-amd64` or `ba-togo-windows-amd64.exe` from the [Releases page](https://github.com/arisu-archive/bluearchive-togo/releases).

### Go install

Requires a C compiler (CGO is required by `github.com/smacker/go-tree-sitter`):

```bash
go install github.com/arisu-archive/bluearchive-togo/cmd/ba-togo@latest
```

### From source

```bash
git clone https://github.com/arisu-archive/bluearchive-togo.git
cd bluearchive-togo
go build -o ba-togo ./cmd/ba-togo
```

## Usage

### Go JSON models (`go`)

Go is the default target (`--target go` may be omitted). Go targets require `--module`:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_go \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol"
```

### Go MemoryPack DAOs (`go-memorypack`)

Use `--target go-memorypack` with `--roots` to generate a self-contained MemoryPack package targeting `github.com/arisu-archive/memorypack-go/v2`. When `--roots` is set, `--namespace` is optional and `decode.go` is emitted for each root type:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_battle \
  --module github.com/myuser/myproject \
  --roots "MX.GameData.DAO.Battle.SkillLogicDAO" \
  --target go-memorypack
```

Multiple roots can be comma-separated or repeated (`--roots A,B` or `--roots A --roots B`).

### Python Pydantic v2 models (`python`)

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_python \
  --namespace "MX.NetworkProtocol" \
  --target python
```

Generated Python modules require Python 3.11+ and Pydantic v2 at runtime. `ba-togo` does not install Python or Pydantic.

### Combined targets

Generate multiple targets from one parse by comma-separating or repeating `--target`:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol" \
  --target go,python
```

### Go namespace mappings

Map a C# namespace to an external Go import path, with an optional import alias:

```bash
ba-togo convert \
  --input ./decompiled_csharp \
  --output ./generated_go \
  --module github.com/myuser/myproject \
  --namespace "MX.NetworkProtocol" \
  --map "MX.Data=github.com/myuser/myproject/data" \
  --map "MX.Core=coremodels:github.com/myuser/myproject/core"
```

> [!NOTE]
> `--map` applies to `go` and `go-memorypack` targets (mapped namespaces are imported rather than regenerated). `--omit-empty` and `--omit-zero` apply only to `go` JSON struct tags. Python resolution always includes reachable models in `models.py`.

## Options

### `convert` flags

| Flag | Short | Description | Required |
| --- | --- | --- | --- |
| `--input` | `-i` | Decompiled C# file or directory (scanned recursively for `*.cs`) | Yes |
| `--output` | `-o` | Destination directory | Yes |
| `--namespace` | `-n` | Exact C# namespace or prefix ending in `.*` | Unless `--roots` is set |
| `--roots` | | Fully-qualified C# root type names for transitive closure (comma-separated or repeatable) | Unless `--namespace` is set |
| `--target` | | Output target: `go`, `python`, or `go-memorypack` (comma-separated or repeatable; default `go`) | No |
| `--module` | `-m` | Go module base path | When `go` or `go-memorypack` is selected |
| `--map` | | Go namespace mapping as `Namespace=importPath` or `Namespace=alias:importPath` (repeatable) | No |
| `--omit-empty` | | Add `omitempty` to generated `go` JSON struct tags | No |
| `--omit-zero` | | Add `omitzero` to generated `go` JSON struct tags | No |

### Global flags

| Flag | Short | Description |
| --- | --- | --- |
| `--verbose` | `-v` | Enable debug logging (written to `stderr`) |
| `--json` | `-j` | Emit structured JSON logs via logrus (written to `stderr`) |
| `--version` | | Print the `ba-togo` version and exit |
| `--help` | `-h` | Show command help |

## Output layout

With a single selected target, artifacts are written directly below `--output`:

```text
generated_go/                  generated_memorypack/          generated_python/
├── unity_types.go             ├── unity_types.go             ├── __init__.py
├── mx_types.go                ├── unions.go    (if unions)   └── models.py
└── AccountInfo.go             ├── decode.go    (if --roots)
                               └── SampleEffectDAO.go
```

With multiple targets, each target writes into its own subdirectory (`go/`, `go-memorypack/`, `python/`) to avoid filename collisions:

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

<details>
<summary><strong>Go JSON (<code>--target go</code>)</strong></summary>

| C# input | Go output |
| --- | --- |
| `sbyte`, `short`, `int`, `long` | `int8`, `int16`, `int32`, `int64` |
| `byte`, `ushort`, `uint`, `ulong` | `byte`, `uint16`, `uint32`, `uint64` |
| `float`, `double`, `decimal` | `float32`, `float64`, `float64` |
| `bool`, `string`, `char`, `object` | `bool`, `string`, `rune`, `any` |
| `DateTime` | `MxTime` |
| `TimeSpan` | `time.Duration` |
| `T[]`, `List<T>`, `IEnumerable<T>`, etc. | `[]T` |
| `Dictionary<K, V>` | `*mapx.OrderedMap[K, V]` |
| `T?`, `Nullable<T>` | `*T` |
| `TypedJsonWrapper<T>` | `T` |
| Unity vectors, `Quaternion`, `Color` | Generated helpers in `unity_types.go` |

</details>

<details>
<summary><strong>Go MemoryPack (<code>--target go-memorypack</code>)</strong></summary>

| C# input | Go output |
| --- | --- |
| `bool`, `byte`, `sbyte`, `short`, `ushort`, `int`, `uint`, `long`, `ulong` | `bool`, `byte`, `int8`, `int16`, `uint16`, `int32`, `uint32`, `int64`, `uint64` |
| `float`, `double`, `char` | `float32`, `float64`, `uint16` |
| `string` | `*string` |
| `T?`, `Nullable<T>` | `*T` (if not already nullable) |
| `T[]`, `List<T>`, `HashSet<T>`, `IEnumerable<T>`, etc. | `[]T` |
| Opaque abstract/interface collection elements (without `[MemoryPackUnion]`) | Generated opaque marker type |
| `[MemoryPackUnion]` abstract base / interface | Go interface + `unions.go` registration |
| Unity vectors, `Quaternion`, `Color` | Generated helpers in `unity_types.go` |

</details>

<details>
<summary><strong>Python Pydantic v2 (<code>--target python</code>)</strong></summary>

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
| `KeyValuePair<K, V>` | `tuple[K, V]` |
| Tuple types | `tuple[T1, T2, ...]` |
| `TypedJsonWrapper<T>` | `T` |
| Custom classes and enums | Generated Pydantic model or `Enum` |
| Unity vectors, `Quaternion`, `Color` | Generated shared Pydantic helper models |

Python integers do not enforce C# fixed-width bounds.

</details>

## How it works

`ba-togo` runs a strict, acyclic pipeline split across `cmd/ba-togo` and 10 `internal/` packages (with CGO isolated solely inside `internal/parser`):

```text
CLI options (cmd/ba-togo -> internal/cli)
  -> C# parser (internal/parser, tree-sitter CGO)
  -> Shared class registry (internal/csharp)
  -> Per-target resolution & schema normalization (internal/resolve, internal/memorypack, internal/schema)
  -> Target code generation (internal/golang, internal/python)
  -> Path-validated batch file output (internal/artifact)
```

See [`ARCHITECTURE.md`](ARCHITECTURE.md) for package boundaries and design details.

## Development

Development requires:

- Go (`go 1.24.3` with `toolchain go1.27.5` declared in [`go.mod`](go.mod))
- A C compiler (required for CGO via `github.com/smacker/go-tree-sitter`)
- [Task](https://taskfile.dev/) (`task`)

All repository tools (`golangci-lint`, `lefthook`, `govulncheck`, `actionlint`, `gitleaks`, `editorconfig-checker`, `pinact`) are version-pinned in [`Taskfile.yml`](Taskfile.yml) and run via `go run ...@version`:

```bash
task doctor            # Show active Go and pinned tool versions
task hooks:install     # Install Lefthook Git hooks
task ci                # Run full local CI suite (build, vet, vet:cross, fmt, lint, mod, hooks, editorconfig, actions, secrets, test:race)
task vulncheck         # Run govulncheck against reachable packages
```

To run the Python/Pydantic v2 runtime integration tests (tagged `//go:build integration`), install the pinned Python test dependency and run `task test:integration`:

```bash
python3 -m pip install -r requirements-test.txt
task test:integration
```

`task vet:cross` runs Windows CGO `go vet` via `x86_64-w64-mingw32-gcc` on Linux CI (and locally when MinGW is installed), and runs natively on Windows.

Further documentation:

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — 10-package `internal/` layout and CGO boundary
- [`CONTRIBUTING.md`](CONTRIBUTING.md) — setup, `Taskfile.yml` tasks, and Lefthook Git hooks
- [`SECURITY.md`](SECURITY.md) — vulnerability reporting policy
- [`docs/README.md`](docs/README.md) — documentation index and historical design specs

## Limitations

- Converts data structures, enums, and serialization metadata only; method bodies and application logic are not translated.
- Does not preserve C# runtime behavior, delegates, or events.
- Supports common generic model shapes rather than arbitrary generic constraints.
- Conversion accuracy depends on decompiled C# input that tree-sitter and the converter rules can recognize.

## License

This project is licensed under the **GNU General Public License v2.0 (GPL-2.0)** — see [`LICENSE`](LICENSE) for details.

## Acknowledgments

- [tree-sitter](https://tree-sitter.github.io/) and [tree-sitter-c-sharp](https://github.com/tree-sitter/tree-sitter-c-sharp) for C# parsing
- [Cobra](https://github.com/spf13/cobra) for the CLI framework
- [memorypack-go](https://github.com/arisu-archive/memorypack-go) for the Go MemoryPack runtime
- The Blue Archive community for research and tooling support

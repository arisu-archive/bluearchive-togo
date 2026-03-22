# Blue Archive TOGO - C# to Go Code Converter

![Global Version](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fba.pokeguy.dev%2Fcom.nexon.bluearchive%2Fversion.txt&query=%24&prefix=v&style=for-the-badge&logo=nexon&label=Global&color=0099ff) ![Japan Version](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fba.pokeguy.dev%2Fcom.YostarJP.BlueArchive%2Fversion.txt&query=%24&prefix=v&style=for-the-badge&logo=googleplay&label=Yostar&color=7d3cc8)

[![Go Version](https://img.shields.io/github/go-mod/go-version/arisu-archive/bluearchive-togo?style=for-the-badge)](go.mod)
[![Build Status](https://img.shields.io/github/actions/workflow/status/arisu-archive/bluearchive-togo/ci.yml?style=for-the-badge)](https://github.com/arisu-archive/bluearchive-togo/actions)
[![Coverage Status](https://img.shields.io/codecov/c/github/arisu-archive/bluearchive-togo?style=for-the-badge)](https://codecov.io/gh/arisu-archive/bluearchive-togo)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg?style=for-the-badge)](LICENSE)

Blue Archive TOGO is a specialized command-line tool that converts decompiled C# source code into idiomatic Go code using advanced static analysis with tree-sitter. Designed for Blue Archive game data structures, it preserves type relationships and generates clean, maintainable Go packages.

## Features

- 🔄 Converts C# classes to Go structs with accurate type mappings
- 🧩 Preserves type relationships and cross-references between classes
- 📦 Automatic package organization with custom namespace mappings
- 🔍 Smart type resolution with auto-discovery of dependencies
- 🌐 Handles interfaces, inheritance, and complex type hierarchies
- 📂 Processes entire directories recursively
- 🏷️ Generates appropriate Go struct tags and comments
- 📊 Maintains field ordering and modifiers
- ✅ Validation of type references and imports
- 📈 Verbose logging for debugging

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

### Basic Conversion

Convert a C# namespace to Go code:

```bash
ba-togo convert \
  -i ./decompiled_csharp \
  -o ./output \
  -m github.com/myuser/myproject \
  -n "MX.NetworkProtocol"
```

### With Namespace Mappings

Map C# namespaces to specific Go import paths:

```bash
ba-togo convert \
  -i ./decompiled_csharp \
  -o ./output \
  -m github.com/myuser/myproject \
  -n "MX.NetworkProtocol" \
  --map "MX.Data=github.com/myuser/myproject/data" \
  --map "MX.Core=github.com/myuser/myproject/core"
```

### With Import Aliases

Use custom aliases for imported packages:

```bash
ba-togo convert \
  -i ./decompiled_csharp \
  -o ./output \
  -m github.com/myuser/myproject \
  -n "MX.NetworkProtocol" \
  --map "MX.Data=datamodels:github.com/myuser/myproject/data"
```

### Command-Line Options

| Flag | Short | Description | Required |
|------|-------|-------------|----------|
| `--input` | `-i` | Input C# source file or directory | ✅ |
| `--output` | `-o` | Output directory for Go files | ✅ |
| `--module` | `-m` | Go module base path for import paths | ✅ |
| `--namespace` | `-n` | Target C# namespace to convert (supports wildcards) | ✅ |
| `--map` | | Namespace mapping: `Namespace=importPath` or `Namespace=alias:importPath` | ❌ |
| `--omit-empty` | | Add `omitempty` to JSON struct tags | ❌ |
| `--omit-zero` | | Add `omitzero` to JSON struct tags | ❌ |

## Example Conversion

### Input (C#)
```csharp
namespace MX.NetworkProtocol
{
    public class AccountInfo
    {
        public long UserId { get; set; }
        public string Nickname { get; set; }
        public List<ItemInfo> Items { get; set; }
    }

    public class ItemInfo
    {
        public int ItemId { get; set; }
        public int Count { get; set; }
    }
}
```

### Output (Go)
```go
package networkprotocol

type AccountInfo struct {
    UserId   int64      `json:"userId"`
    Nickname string     `json:"nickname"`
    Items    []ItemInfo `json:"items"`
}

type ItemInfo struct {
    ItemId int32 `json:"itemId"`
    Count  int32 `json:"count"`
}
```

## Technical Overview

### Architecture

```mermaid
graph TD
    A[CLI - convert] --> B[Converter<br/>Orchestrator]
    B --> C[Parser<br/>Tree-sitter]
    B --> D[Type Registry<br/>& Resolver]
    D --> E[Generator<br/>Go CodeGen]
    E --> F[Writer<br/>File Output]
    
    style A fill:#e1f5ff,stroke:#0099ff,stroke-width:2px
    style B fill:#fff3e0,stroke:#ff9800,stroke-width:2px
    style C fill:#f3e5f5,stroke:#9c27b0,stroke-width:2px
    style D fill:#e8f5e9,stroke:#4caf50,stroke-width:2px
    style E fill:#fce4ec,stroke:#e91e63,stroke-width:2px
    style F fill:#e0f2f1,stroke:#009688,stroke-width:2px
```

### Processing Pipeline

1. **Parsing** - Tree-sitter parses C# source into AST
2. **Extraction** - Extracts ClassInfo structures from AST
3. **Registration** - Registers all types in global registry
4. **Filtering** - Filters classes by target namespace
5. **Discovery** - Auto-discovers cross-referenced types
6. **Resolution** - Resolves all type references and imports
7. **Generation** - Generates Go code with proper formatting
8. **Validation** - Validates generated code structure
9. **Output** - Writes Go files to output directory

### Key Components

| Component | Responsibility | Location |
|-----------|----------------|----------|
| Parser | C# AST parsing with tree-sitter | `pkg/parser/` |
| Converter | Conversion orchestration | `pkg/converter/` |
| Type Registry | Type storage and lookup | `pkg/converter/types/` |
| Type Resolver | Type reference resolution | `pkg/converter/types/` |
| Type Mapper | C# to Go type conversion | `pkg/converter/types/` |
| Generator | Go code generation | `pkg/generator/` |
| Writer | File I/O operations | `pkg/writer/` |

### Type Mapping

| C# Type | Go Type | Notes |
|---------|---------|-------|
| `int`, `Int32` | `int32` | |
| `long`, `Int64` | `int64` | |
| `string` | `string` | |
| `bool` | `bool` | |
| `float` | `float32` | |
| `double` | `float64` | |
| `DateTime` | `MxTime` | Custom time type with JSON marshaling |
| `TimeSpan` | `time.Duration` | Duration conversion |
| `List<T>` | `[]T` | Slice conversion |
| `Dictionary<K,V>` | `*mapx.OrderedMap[K, V]` | Map conversion as C# preserves insertion order |
| `KeyValuePair<K,V>` | `struct{ Key K; Value V }` | Inline struct |
| `Tuple<T1,T2,...>` | `struct{ Item1 T1; ... }` | Inline struct |
| `TypedJsonWrapper<T>` | `T` | Unwrapped to inner type |
| `T?` (nullable) | `*T` | Pointer for nullability |
| Custom classes | Package qualified | Auto-resolved |

## Development

### Prerequisites

- Go 1.24.3 or higher
- Git

### Project Structure

```
bluearchive-togo/
├── cmd/
│   └── ba-togo/          # CLI entry point
├── internal/
│   └── command/          # Command implementations
│       ├── convert/      # Convert command
│       └── root/         # Root command
├── pkg/
│   ├── converter/        # Main conversion logic
│   │   ├── model/        # Data structures
│   │   └── types/        # Type system (registry, resolver, mapper)
│   ├── generator/        # Go code generation
│   ├── parser/           # C# parsing (tree-sitter)
│   └── writer/           # File output
└── README.md             # This file
```

### Building

```bash
# Build the binary
go build -o ba-togo ./cmd/ba-togo

# Run tests
go test ./...

# Run tests with coverage
go test -cover ./...

# Format code
go fmt ./...

# Run linter
golangci-lint run
```

### Testing

```bash
# Run all tests
go test ./...

# Run tests with verbose output
go test -v ./...

# Run specific package tests
go test ./pkg/converter/...

# Generate coverage report
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

## Limitations

Blue Archive TOGO is designed for data structure conversion and has the following limitations:

- ❌ Does not convert method bodies or logic
- ❌ Does not preserve C# runtime semantics
- ❌ Partial support for generics (common cases covered)
- ❌ Does not handle delegates, events, or C# attributes
- ❌ Requires properly decompiled C# source code
- ✅ Best for converting data models and DTOs

## Contributing

We welcome contributions! Please follow these guidelines:

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Write tests for your changes
4. Ensure all tests pass (`go test ./...`)
5. Format your code (`go fmt ./...`)
6. Commit your changes (`git commit -m 'Add amazing feature'`)
7. Push to the branch (`git push origin feature/amazing-feature`)
8. Open a Pull Request

Please follow Go style guidelines and include appropriate test coverage.

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Acknowledgments

- [tree-sitter](https://tree-sitter.github.io/) for powerful parsing infrastructure
- [tree-sitter-c-sharp](https://github.com/tree-sitter/tree-sitter-c-sharp) for C# grammar
- [Cobra](https://github.com/spf13/cobra) for CLI framework
- Blue Archive community for inspiration and support

---

**Disclaimer**: This tool is designed for converting decompiled C# data structures. Conversion accuracy depends on the quality of the decompiled source code. Method bodies and runtime behavior are not preserved.

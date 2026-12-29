package csharp

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TypeKind identifies the shape of a C# type expression.
type TypeKind uint8

// TypeExpr is a parsed, language-neutral C# type expression.
type TypeExpr struct {
	Kind      TypeKind
	Name      string
	Arguments []TypeExpr
	Element   *TypeExpr
}

type typeParser struct {
	input    string
	position int
}

const (
	// TypeInvalid marks an uninitialized or malformed C# type expression.
	TypeInvalid TypeKind = iota
	// TypeNamed marks a named (optionally generic) C# type.
	TypeNamed
	// TypeArray marks a single-dimension C# array type (T[]).
	TypeArray
	// TypeNullable marks a nullable C# type (T?).
	TypeNullable
)

var errEmptyTypeExpr = errors.New("parse C# type: empty expression")

// ParseTypeExpr parses a C# named, generic, array, or nullable type.
func ParseTypeExpr(raw string) (TypeExpr, error) {
	p := typeParser{input: strings.TrimSpace(raw)}
	if p.input == "" {
		return TypeExpr{}, errEmptyTypeExpr
	}

	expression, err := p.parseType()
	if err != nil {
		return TypeExpr{}, fmt.Errorf("parse C# type %q: %w", raw, err)
	}
	p.skipSpace()
	if p.position != len(p.input) {
		return TypeExpr{}, fmt.Errorf("parse C# type %q: unexpected token at offset %d", raw, p.position)
	}
	return expression, nil
}

// UnwrapNullable extracts T from T? or Nullable<T> / System.Nullable<T>.
func (t TypeExpr) UnwrapNullable() (TypeExpr, bool) {
	if t.Kind == TypeNullable && t.Element != nil {
		return *t.Element, true
	}
	if t.Kind == TypeNamed && (t.Name == "Nullable" || t.Name == "System.Nullable") && len(t.Arguments) == 1 {
		return t.Arguments[0], true
	}
	return TypeExpr{}, false
}

// IsGenericCollectionBase reports whether t is a known generic collection base
// type with matching arity (2 for KeyedCollection, 1 for Collection/*).
func (t TypeExpr) IsGenericCollectionBase() bool {
	if t.Kind != TypeNamed {
		return false
	}
	switch ShortName(t.Name) {
	case "KeyedCollection":
		return len(t.Arguments) == 2
	case "Collection", "ObservableCollection", "ReadOnlyCollection", "ReadOnlyObservableCollection":
		return len(t.Arguments) == 1
	default:
		return false
	}
}

// String renders t back into C# type syntax.
func (t TypeExpr) String() string {
	switch t.Kind {
	case TypeNamed:
		if len(t.Arguments) == 0 {
			return t.Name
		}
		args := make([]string, len(t.Arguments))
		for i, arg := range t.Arguments {
			args[i] = arg.String()
		}
		return t.Name + "<" + strings.Join(args, ", ") + ">"
	case TypeArray:
		if t.Element != nil {
			return t.Element.String() + "[]"
		}
	case TypeNullable:
		if t.Element != nil {
			return t.Element.String() + "?"
		}
	case TypeInvalid:
		return "<invalid>"
	}
	return "<invalid>"
}

func (p *typeParser) parseType() (TypeExpr, error) {
	p.skipSpace()
	name, err := p.parseName()
	if err != nil {
		return TypeExpr{}, err
	}

	expression := TypeExpr{Kind: TypeNamed, Name: name}
	p.skipSpace()
	if p.consume('<') {
		expression.Arguments, err = p.parseArguments()
		if err != nil {
			return TypeExpr{}, err
		}
	}

	for {
		p.skipSpace()
		switch {
		case p.consume('?'):
			inner := expression
			expression = TypeExpr{Kind: TypeNullable, Element: &inner}
		case p.consumeString("[]"):
			inner := expression
			expression = TypeExpr{Kind: TypeArray, Element: &inner}
		default:
			return expression, nil
		}
	}
}

func (p *typeParser) parseArguments() ([]TypeExpr, error) {
	p.skipSpace()
	if p.peek('>') {
		return nil, errors.New("generic type has no arguments")
	}

	arguments := make([]TypeExpr, 0, 2)
	for {
		argument, err := p.parseType()
		if err != nil {
			return nil, err
		}
		arguments = append(arguments, argument)

		p.skipSpace()
		if p.consume('>') {
			return arguments, nil
		}
		if !p.consume(',') {
			return nil, fmt.Errorf("expected ',' or '>' at offset %d", p.position)
		}
		p.skipSpace()
		if p.peek('>') {
			return nil, fmt.Errorf("generic type has an empty argument at offset %d", p.position)
		}
	}
}

func (p *typeParser) parseName() (string, error) {
	start := p.position
	segmentStart := true
	for p.position < len(p.input) {
		r, width := utf8.DecodeRuneInString(p.input[p.position:])
		if r == utf8.RuneError && width == 1 {
			return "", fmt.Errorf("invalid UTF-8 at offset %d", p.position)
		}
		switch {
		case r == '.':
			if segmentStart {
				return "", fmt.Errorf("invalid qualified name at offset %d", p.position)
			}
			segmentStart = true
			p.position += width
		case r == '_' || unicode.IsLetter(r) || (!segmentStart && unicode.IsDigit(r)):
			segmentStart = false
			p.position += width
		default:
			if start == p.position || segmentStart {
				return "", fmt.Errorf("expected type name at offset %d", p.position)
			}
			return p.input[start:p.position], nil
		}
	}
	if start == p.position || segmentStart {
		return "", fmt.Errorf("expected type name at offset %d", p.position)
	}
	return p.input[start:p.position], nil
}

func (p *typeParser) skipSpace() {
	for p.position < len(p.input) {
		r, width := utf8.DecodeRuneInString(p.input[p.position:])
		if !unicode.IsSpace(r) {
			return
		}
		p.position += width
	}
}

func (p *typeParser) consume(want byte) bool {
	if p.position >= len(p.input) || p.input[p.position] != want {
		return false
	}
	p.position++
	return true
}

func (p *typeParser) consumeString(want string) bool {
	if !strings.HasPrefix(p.input[p.position:], want) {
		return false
	}
	p.position += len(want)
	return true
}

func (p *typeParser) peek(want byte) bool {
	return p.position < len(p.input) && p.input[p.position] == want
}

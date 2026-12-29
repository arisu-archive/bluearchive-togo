package golang

// GetUnityTypesFile generates a unity_types.go file with common Unity math types.
func GetUnityTypesFile(packageName string) string {
	return `package ` + packageName + `

// Unity Engine math types

type Vector2 struct {
	X float32
	Y float32
}

type Vector3 struct {
	X float32
	Y float32
	Z float32
}

type Vector4 struct {
	X float32
	Y float32
	Z float32
	W float32
}

type Quaternion struct {
	X float32
	Y float32
	Z float32
	W float32
}

type Color struct {
	R float32
	G float32
	B float32
	A float32
}
`
}

// GetMxTypesFile generates an mx_types.go file with custom MX types.
func GetMxTypesFile(packageName string) string {
	return `package ` + packageName + `

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ResponsePacket represents a generic response packet structure.
func (r *ResponsePacket) GetResponsePacket() *ResponsePacket {
	return r
}

// SetResponsePacket sets the response packet data.
func (r *ResponsePacket) SetResponsePacket(nr ResponsePacket) {
	*r = nr
}

// MxTime represents a custom time type for MX protocol.
type MxTime time.Time

// MarshalJSON implements the json.Marshaler interface.
func (mt MxTime) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(time.Time(mt).Format("2006-01-02T15:04:05"))
	if err != nil {
		return nil, fmt.Errorf("failed to marshal mx time: %w", err)
	}
	return b, nil
}

// UnmarshalJSON implements the json.Unmarshaler interface.
func (mt *MxTime) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), "\"")
	parsedTime, err := time.Parse("2006-01-02T15:04:05", s)
	if err != nil {
		parsedTime, err = time.Parse(time.RFC3339, s)
		if err != nil {
			return fmt.Errorf("failed to unmarshal mx time: %w", err)
		}
	}
	*mt = MxTime(parsedTime)
	return nil
}

// Add adds a duration to the MxTime and returns a new MxTime.
func (mt MxTime) Add(d time.Duration) MxTime {
	return MxTime(time.Time(mt).Add(d))
}

func (mt MxTime) IsZero() bool {
	return time.Time(mt).IsZero()
}

func (mt MxTime) After(u MxTime) bool {
	return time.Time(mt).After(time.Time(u))
}

func (mt MxTime) Before(u MxTime) bool {
	return time.Time(mt).Before(time.Time(u))
}

func (mt MxTime) Compare(u MxTime) int {
	return time.Time(mt).Compare(time.Time(u))
}

func (mt MxTime) Equal(u MxTime) bool {
	return time.Time(mt).Equal(time.Time(u))
}
`
}

func getMemoryPackUnityTypesFile(packageName string) string {
	return `package ` + packageName + `

// Unity Engine math types (unmanaged sequential MemoryPack layout).

type Vector2 struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
}

func (Vector2) MemoryPackUnmanaged() {}

type Vector3 struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
	Z float32 ` + "`json:\"Z\"`" + `
}

func (Vector3) MemoryPackUnmanaged() {}

type Vector4 struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
	Z float32 ` + "`json:\"Z\"`" + `
	W float32 ` + "`json:\"W\"`" + `
}

func (Vector4) MemoryPackUnmanaged() {}

type Quaternion struct {
	X float32 ` + "`json:\"X\"`" + `
	Y float32 ` + "`json:\"Y\"`" + `
	Z float32 ` + "`json:\"Z\"`" + `
	W float32 ` + "`json:\"W\"`" + `
}

func (Quaternion) MemoryPackUnmanaged() {}

type Color struct {
	R float32 ` + "`json:\"R\"`" + `
	G float32 ` + "`json:\"G\"`" + `
	B float32 ` + "`json:\"B\"`" + `
	A float32 ` + "`json:\"A\"`" + `
}

func (Color) MemoryPackUnmanaged() {}
`
}

package generator

// GetUnityTypesFile generates a unity_types.go file with common Unity math types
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

# package sub

    import "example.com/demo/sub"

Module example.com/demo. HTML page: index.html.

Package sub uses package demo.

## Constants

```go
const Unit = demo.Metre
```

Unit is the unit that sub uses.

## Functions

### func Total

```go
func Total(shapes ...demo.Shape) float64
```

Total returns the sum of the areas.


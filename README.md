# portrait-preflight-go

Offline portrait input readiness and face-crop framing checks in Go, with zero external dependencies.

Maintained by the [Face Lookup](https://facelookup.net/) team to share our pre-upload image quality checks for authorized portrait searches. This module evaluates technical image readiness only (dimensions, crop margins, brightness, sharpness, and header integrity); it does not verify identity or call external APIs.

## Installation

```sh
go get github.com/facelookup/portrait-preflight-go@v0.1.0
```

Requires Go 1.22 or newer.

## Quick Start

```go
package main

import (
	"fmt"

	preflight "github.com/facelookup/portrait-preflight-go"
)

func main() {
	luma := 132.0
	sharpness := 95.0

	report, err := preflight.Evaluate(preflight.PortraitInput{
		Width:        1080,
		Height:       1350,
		Format:       "jpeg",
		FileBytes:    380_000,
		Face:         &preflight.Box{X: 340, Y: 280, Width: 400, Height: 440},
		MeanLuma:     &luma,
		SharpnessVar: &sharpness,
	}, preflight.DefaultThresholds())
	if err != nil {
		panic(err)
	}

	fmt.Printf("status=%s score=%d\n", report.Status, report.Score)
	if report.RecommendedCrop != nil {
		fmt.Printf("recommended crop: %+v\n", *report.RecommendedCrop)
	}
}
```

### Example Output

```text
status=ready score=100
recommended crop: {X:200 Y:126 Width:680 Height:748}
```

### Invalid Input Handling

Malformed values return an error instead of silently scoring invalid geometry:

```go
_, err := preflight.Evaluate(preflight.PortraitInput{
	Width:  500,
	Height: 500,
	Face:   &preflight.Box{X: 450, Y: 100, Width: 100, Height: 100},
}, preflight.DefaultThresholds())
// err != nil -> "preflight: face box exceeds image bounds"
```

## Image Header Check

Use `CheckImageHeader(r io.Reader)` to read PNG/JPEG width, height, and format using the Go standard library without decoding full pixel buffers. Truncated or unsupported streams return an error.

## Running Tests

```sh
go test -v ./...
```

## License

MIT — see [LICENSE](LICENSE).

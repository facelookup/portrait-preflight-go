package preflight_test

import (
	"fmt"

	preflight "github.com/facelookup/portrait-preflight-go"
)

func ExampleEvaluate() {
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

	fmt.Printf("status=%s score=%d crop=%dx%d\n",
		report.Status, report.Score,
		report.RecommendedCrop.Width, report.RecommendedCrop.Height,
	)
	// Output:
	// status=ready score=100 crop=680x748
}

func ExampleSuggestedCrop() {
	crop, err := preflight.SuggestedCrop(800, 800, preflight.Box{X: 250, Y: 200, Width: 300, Height: 300}, 0.35)
	if err != nil {
		panic(err)
	}
	fmt.Printf("x=%d y=%d w=%d h=%d\n", crop.X, crop.Y, crop.Width, crop.Height)
	// Output:
	// x=145 y=95 w=510 h=510
}

package preflight_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	preflight "github.com/facelookup/portrait-preflight-go"
)

func floatPtr(v float64) *float64 { return &v }

func TestEvaluateReadyPortrait(t *testing.T) {
	in := preflight.PortraitInput{
		Width:        1000,
		Height:       1200,
		Format:       "jpeg",
		FileBytes:    450_000,
		Face:         &preflight.Box{X: 300, Y: 250, Width: 360, Height: 400},
		MeanLuma:     floatPtr(128.0),
		SharpnessVar: floatPtr(110.5),
	}

	rep, err := preflight.Evaluate(in, preflight.DefaultThresholds())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Status != preflight.StatusReady {
		t.Fatalf("expected status %q, got %q", preflight.StatusReady, rep.Status)
	}
	if rep.Score != 100 {
		t.Fatalf("expected score 100, got %d", rep.Score)
	}
	if rep.RecommendedCrop == nil {
		t.Fatal("expected RecommendedCrop to be populated")
	}
	if rep.RecommendedCrop.Width <= in.Face.Width || rep.RecommendedCrop.Height <= in.Face.Height {
		t.Fatalf("expected padded crop larger than face box, got %+v", rep.RecommendedCrop)
	}
}

func TestEvaluateWarningsAndRejections(t *testing.T) {
	t.Run("dark and blurry photo produces warning", func(t *testing.T) {
		in := preflight.PortraitInput{
			Width:        800,
			Height:       800,
			Format:       "png",
			Face:         &preflight.Box{X: 250, Y: 250, Width: 300, Height: 300},
			MeanLuma:     floatPtr(22.0),
			SharpnessVar: floatPtr(12.0),
		}
		rep, err := preflight.Evaluate(in, preflight.DefaultThresholds())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Status != preflight.StatusWarning {
			t.Fatalf("expected warning, got %q", rep.Status)
		}
		if rep.Score != 60 {
			t.Fatalf("expected score 60, got %d", rep.Score)
		}
	})

	t.Run("tight crop near edge triggers framing warning", func(t *testing.T) {
		in := preflight.PortraitInput{
			Width:  400,
			Height: 400,
			Face:   &preflight.Box{X: 5, Y: 10, Width: 350, Height: 350},
		}
		rep, err := preflight.Evaluate(in, preflight.DefaultThresholds())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Status != preflight.StatusWarning {
			t.Fatalf("expected warning, got %q", rep.Status)
		}
	})

	t.Run("small face and unsupported format trigger reject", func(t *testing.T) {
		in := preflight.PortraitInput{
			Width:     300,
			Height:    300,
			Format:    "bmp",
			FileBytes: 12 * 1024 * 1024,
			Face:      &preflight.Box{X: 100, Y: 100, Width: 60, Height: 60},
		}
		rep, err := preflight.Evaluate(in, preflight.DefaultThresholds())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Status != preflight.StatusReject {
			t.Fatalf("expected reject, got %q", rep.Status)
		}
		if rep.Score != 0 {
			t.Fatalf("expected clamped score 0, got %d", rep.Score)
		}
	})
}

func TestEvaluateInvalidInputs(t *testing.T) {
	cfg := preflight.DefaultThresholds()
	cases := []struct {
		name  string
		input preflight.PortraitInput
	}{
		{"zero width", preflight.PortraitInput{Width: 0, Height: 500}},
		{"negative file size", preflight.PortraitInput{Width: 500, Height: 500, FileBytes: -1}},
		{"face outside bounds", preflight.PortraitInput{Width: 500, Height: 500, Face: &preflight.Box{X: 450, Y: 100, Width: 100, Height: 100}}},
		{"luma above 255", preflight.PortraitInput{Width: 500, Height: 500, MeanLuma: floatPtr(260)}},
		{"luma NaN", preflight.PortraitInput{Width: 500, Height: 500, MeanLuma: floatPtr(math.NaN())}},
		{"negative sharpness", preflight.PortraitInput{Width: 500, Height: 500, SharpnessVar: floatPtr(-5)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := preflight.Evaluate(tc.input, cfg); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestSuggestedCropClamping(t *testing.T) {
	crop, err := preflight.SuggestedCrop(500, 500, preflight.Box{X: 20, Y: 10, Width: 200, Height: 200}, 0.5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if crop.X != 0 || crop.Y != 0 || crop.Width != 320 || crop.Height != 310 {
		t.Fatalf("unexpected clamped crop: %+v", crop)
	}

	if _, err := preflight.SuggestedCrop(500, 500, preflight.Box{X: 10, Y: 10, Width: 100, Height: 100}, -0.1); err == nil {
		t.Fatal("expected error for negative paddingRatio")
	}
}

func TestCheckImageHeader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	img.Set(0, 0, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	meta, err := preflight.CheckImageHeader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("unexpected header error: %v", err)
	}
	if meta.Width != 640 || meta.Height != 480 || meta.Format != "png" {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	// Truncated header must fail cleanly.
	if _, err := preflight.CheckImageHeader(bytes.NewReader(buf.Bytes()[:8])); err == nil {
		t.Fatal("expected error for truncated PNG header")
	}
	if _, err := preflight.CheckImageHeader(nil); err == nil {
		t.Fatal("expected error for nil reader")
	}
}

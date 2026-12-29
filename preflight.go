// Package preflight evaluates portrait image dimensions, face crop margins,
// brightness, and sharpness before running a reverse face search.
//
// Maintained by the [Face Lookup] team as an offline, zero-dependency Go module
// extracted from our portrait upload readiness guidelines. All checks run
// locally on numeric metadata or image headers; they assess technical photo
// readiness only and do not verify identity or access external services.
//
// [Face Lookup]: https://facelookup.net/
package preflight

import (
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
)

// Status describes the overall readiness of a portrait photo for visual search.
type Status string

const (
	// StatusReady indicates all checked dimensions, framing, and quality metrics pass.
	StatusReady Status = "ready"
	// StatusWarning indicates the photo is usable, but cropping or lighting can be improved.
	StatusWarning Status = "warning"
	// StatusReject indicates the photo fails a hard minimum requirement.
	StatusReject Status = "reject"
)

// Box represents an axis-aligned rectangle in pixel coordinates.
type Box struct {
	X      int
	Y      int
	Width  int
	Height int
}

// PortraitInput holds the metadata and optional quality measurements for one portrait.
type PortraitInput struct {
	// Width and Height are the full image dimensions in pixels.
	Width  int
	Height int
	// Format is an optional lowercase image format name ("jpeg", "jpg", "png", "webp").
	// Leave empty to skip format validation.
	Format string
	// FileBytes is an optional file size in bytes (0 skips file size validation).
	FileBytes int64
	// Face is an optional detected or user-selected face bounding box inside the image.
	Face *Box
	// MeanLuma is an optional average luminance on a 0..255 scale (nil skips brightness check).
	MeanLuma *float64
	// SharpnessVar is an optional Laplacian variance estimate (nil skips sharpness check).
	SharpnessVar *float64
}

// Thresholds controls the minimum and recommended limits used by Evaluate.
type Thresholds struct {
	MinImageEdgePx   int
	MinFaceEdgePx    int
	MaxFileBytes     int64
	MinMarginRatio   float64
	MinLuma          float64
	MaxLuma          float64
	MinSharpnessVar  float64
	MaxFaceAreaRatio float64
}

// DefaultThresholds returns conservative defaults suitable for web portrait uploads.
func DefaultThresholds() Thresholds {
	return Thresholds{
		MinImageEdgePx:   320,
		MinFaceEdgePx:    96,
		MaxFileBytes:     10 * 1024 * 1024,
		MinMarginRatio:   0.08,
		MinLuma:          40,
		MaxLuma:          225,
		MinSharpnessVar:  35,
		MaxFaceAreaRatio: 0.85,
	}
}

// CheckResult records the outcome of a single readiness rule.
type CheckResult struct {
	Name    string
	Status  Status
	Message string
}

// Report summarizes all evaluated checks and an optional padded crop suggestion.
type Report struct {
	Status          Status
	Score           int
	Checks          []CheckResult
	RecommendedCrop *Box
}

// ImageMeta holds basic header metadata decoded from an image stream.
type ImageMeta struct {
	Width  int
	Height int
	Format string
}

// CheckImageHeader decodes image dimensions and format from r without decoding full pixel data.
// Supports PNG and JPEG via the Go standard library and rejects truncated or invalid headers.
func CheckImageHeader(r io.Reader) (ImageMeta, error) {
	if r == nil {
		return ImageMeta{}, errors.New("preflight: reader must not be nil")
	}
	cfg, format, err := image.DecodeConfig(r)
	if err != nil {
		return ImageMeta{}, fmt.Errorf("preflight: decode image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return ImageMeta{}, errors.New("preflight: decoded image has non-positive dimensions")
	}
	return ImageMeta{
		Width:  cfg.Width,
		Height: cfg.Height,
		Format: strings.ToLower(format),
	}, nil
}

// SuggestedCrop expands a face box by paddingRatio on each side and clamps it to image bounds.
func SuggestedCrop(imgWidth, imgHeight int, face Box, paddingRatio float64) (Box, error) {
	if imgWidth <= 0 || imgHeight <= 0 {
		return Box{}, errors.New("preflight: image dimensions must be positive")
	}
	if err := validateBox(imgWidth, imgHeight, face); err != nil {
		return Box{}, err
	}
	if math.IsNaN(paddingRatio) || math.IsInf(paddingRatio, 0) || paddingRatio < 0 || paddingRatio > 2.0 {
		return Box{}, errors.New("preflight: paddingRatio must be between 0 and 2.0")
	}

	padX := int(math.Round(float64(face.Width) * paddingRatio))
	padY := int(math.Round(float64(face.Height) * paddingRatio))

	x0 := maxInt(0, face.X-padX)
	y0 := maxInt(0, face.Y-padY)
	x1 := minInt(imgWidth, face.X+face.Width+padX)
	y1 := minInt(imgHeight, face.Y+face.Height+padY)

	return Box{
		X:      x0,
		Y:      y0,
		Width:  x1 - x0,
		Height: y1 - y0,
	}, nil
}

// Evaluate validates input constraints and scores technical portrait readiness.
func Evaluate(input PortraitInput, cfg Thresholds) (Report, error) {
	if err := validateInput(input, cfg); err != nil {
		return Report{}, err
	}

	report := Report{
		Status: StatusReady,
		Score:  100,
	}

	add := func(name string, st Status, penalty int, msg string) {
		report.Checks = append(report.Checks, CheckResult{
			Name:    name,
			Status:  st,
			Message: msg,
		})
		report.Score -= penalty
		if st == StatusReject {
			report.Status = StatusReject
		} else if st == StatusWarning && report.Status != StatusReject {
			report.Status = StatusWarning
		}
	}

	// 1. Format check
	if input.Format != "" {
		f := strings.ToLower(strings.TrimSpace(input.Format))
		switch f {
		case "jpeg", "jpg", "png", "webp":
			add("format", StatusReady, 0, fmt.Sprintf("supported format: %s", f))
		default:
			add("format", StatusReject, 40, fmt.Sprintf("unsupported image format %q (use jpeg, png, or webp)", f))
		}
	}

	// 2. File size check
	if input.FileBytes > 0 {
		if input.FileBytes > cfg.MaxFileBytes {
			add("file_size", StatusReject, 30, fmt.Sprintf("file size %d bytes exceeds limit %d bytes", input.FileBytes, cfg.MaxFileBytes))
		} else {
			add("file_size", StatusReady, 0, fmt.Sprintf("file size %d bytes within limit", input.FileBytes))
		}
	}

	// 3. Image resolution check
	minEdge := minInt(input.Width, input.Height)
	if minEdge < cfg.MinImageEdgePx {
		add("image_resolution", StatusReject, 40, fmt.Sprintf("shortest edge %dpx is below minimum %dpx", minEdge, cfg.MinImageEdgePx))
	} else {
		add("image_resolution", StatusReady, 0, fmt.Sprintf("image dimensions %dx%dpx meet minimum", input.Width, input.Height))
	}

	// 4. Face bounding box & framing check
	if input.Face != nil {
		face := *input.Face
		faceMin := minInt(face.Width, face.Height)
		if faceMin < cfg.MinFaceEdgePx {
			add("face_size", StatusReject, 40, fmt.Sprintf("face box %dx%dpx is below minimum %dpx", face.Width, face.Height, cfg.MinFaceEdgePx))
		} else {
			add("face_size", StatusReady, 0, fmt.Sprintf("face box %dx%dpx is large enough for search", face.Width, face.Height))
		}

		leftRatio := float64(face.X) / float64(face.Width)
		topRatio := float64(face.Y) / float64(face.Height)
		rightRatio := float64(input.Width-(face.X+face.Width)) / float64(face.Width)
		bottomRatio := float64(input.Height-(face.Y+face.Height)) / float64(face.Height)
		minMargin := math.Min(math.Min(leftRatio, rightRatio), math.Min(topRatio, bottomRatio))
		areaRatio := float64(face.Width*face.Height) / float64(input.Width*input.Height)

		if minMargin < cfg.MinMarginRatio || areaRatio > cfg.MaxFaceAreaRatio {
			add("face_framing", StatusWarning, 15, "face crop is tight near image edge; keep extra margin around head and chin")
		} else {
			add("face_framing", StatusReady, 0, "face framing includes sufficient margin")
		}

		if crop, err := SuggestedCrop(input.Width, input.Height, face, 0.35); err == nil {
			report.RecommendedCrop = &crop
		}
	}

	// 5. Brightness check
	if input.MeanLuma != nil {
		luma := *input.MeanLuma
		switch {
		case luma < cfg.MinLuma:
			add("brightness", StatusWarning, 20, fmt.Sprintf("mean luminance %.1f is dark (recommended %.0f..%.0f)", luma, cfg.MinLuma, cfg.MaxLuma))
		case luma > cfg.MaxLuma:
			add("brightness", StatusWarning, 20, fmt.Sprintf("mean luminance %.1f is overexposed (recommended %.0f..%.0f)", luma, cfg.MinLuma, cfg.MaxLuma))
		default:
			add("brightness", StatusReady, 0, fmt.Sprintf("mean luminance %.1f is well balanced", luma))
		}
	}

	// 6. Sharpness check
	if input.SharpnessVar != nil {
		sharp := *input.SharpnessVar
		if sharp < cfg.MinSharpnessVar {
			add("sharpness", StatusWarning, 20, fmt.Sprintf("sharpness variance %.1f indicates motion or focus blur (min %.1f)", sharp, cfg.MinSharpnessVar))
		} else {
			add("sharpness", StatusReady, 0, fmt.Sprintf("sharpness variance %.1f looks crisp", sharp))
		}
	}

	if report.Score < 0 {
		report.Score = 0
	}
	return report, nil
}

func validateInput(input PortraitInput, cfg Thresholds) error {
	if input.Width <= 0 || input.Height <= 0 {
		return errors.New("preflight: image Width and Height must be positive")
	}
	if input.FileBytes < 0 {
		return errors.New("preflight: FileBytes must not be negative")
	}
	if cfg.MinImageEdgePx <= 0 || cfg.MinFaceEdgePx <= 0 || cfg.MaxFileBytes <= 0 {
		return errors.New("preflight: threshold minimums and MaxFileBytes must be positive")
	}
	if input.Face != nil {
		if err := validateBox(input.Width, input.Height, *input.Face); err != nil {
			return err
		}
	}
	if input.MeanLuma != nil {
		v := *input.MeanLuma
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 255 {
			return errors.New("preflight: MeanLuma must be between 0 and 255")
		}
	}
	if input.SharpnessVar != nil {
		v := *input.SharpnessVar
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return errors.New("preflight: SharpnessVar must be non-negative")
		}
	}
	return nil
}

func validateBox(imgWidth, imgHeight int, b Box) error {
	if b.Width <= 0 || b.Height <= 0 {
		return errors.New("preflight: face box Width and Height must be positive")
	}
	if b.X < 0 || b.Y < 0 || b.X+b.Width > imgWidth || b.Y+b.Height > imgHeight {
		return errors.New("preflight: face box exceeds image bounds")
	}
	return nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

package app

import (
	"cullsnap/internal/describe"
	"cullsnap/internal/vlm"
	"fmt"
)

// InstructionCheck is what would become of the person's instructions.
type InstructionCheck struct {
	Kept    string   `json:"kept"`
	Dropped []string `json:"dropped"` // lines that look like CullSnap's own answer format
	// LocalCharacters is how much of Kept the model on this computer reads, if
	// that is not all of it, else 0.
	LocalCharacters int `json:"localCharacters"`
	// What Kept adds to every photo, about.
	TokensPerPhoto int64 `json:"tokensPerPhoto"`
	// USDPerThousandPhotos is what that costs with the chosen provider, and
	// Priced says whether it is known.
	USDPerThousandPhotos float64 `json:"usdPerThousandPhotos"`
	Priced               bool    `json:"priced"`
}

// CheckInstructions says what SetVLMCustomInstructions would keep of a text, and
// what it would cost. It saves nothing.
func (a *App) CheckInstructions(text string) (InstructionCheck, error) {
	if err := a.waitReady(); err != nil {
		return InstructionCheck{}, err
	}
	kept, dropped := vlm.FilterCustomInstructions(text)
	check := InstructionCheck{Kept: kept, Dropped: append([]string{}, dropped...)}
	if local := vlm.LocalInstructions(kept); local != kept {
		check.LocalCharacters = len([]rune(local))
	}
	check.TokensPerPhoto = (int64(len(kept)) + bytesPerToken - 1) / bytesPerToken
	p, ok := a.activeProvider()
	if !ok {
		return check, nil
	}
	profile, err := profileOf(&p)
	if err != nil {
		return InstructionCheck{}, fmt.Errorf("failed to price the instructions: %w", err)
	}
	if price := priceOf(&p, profile); price.Known {
		check.Priced = true
		check.USDPerThousandPhotos = usd(price.Of(check.TokensPerPhoto*1000, 0).Cost)
	}
	return check, nil
}

// The steps that a preview of the prompt can be asked for.
const (
	previewDescribe = "describe"
	previewCompare  = "compare"
)

// PromptPreview is the text that goes with a request, apart from the photos.
type PromptPreview struct {
	System  string `json:"system"`  // CullSnap's instructions
	Yours   string `json:"yours"`   // the person's, as saved
	Message string `json:"message"` // sent with each photo, with example figures
}

// GetPromptPreview returns the prompt of a step, "describe" or "compare". It is
// made by the functions that make what is sent, so that it can't differ.
func (a *App) GetPromptPreview(step string) (PromptPreview, error) {
	if err := a.waitReady(); err != nil {
		return PromptPreview{}, err
	}
	out := PromptPreview{
		System: describe.SystemPrompt(""),
		Yours:  vlm.SanitizeCustomInstructions(a.GetVLMCustomInstructions()),
	}
	switch step {
	case previewDescribe:
		out.Message = describe.Stage4Prompt(describe.Stage4Input{FaceCount: 1, SharpnessScore: 0.75, SharpnessKnown: true})
	case previewCompare:
		example := describe.Stage5Photo{Aesthetic: 0.75, Sharpness: 0.8, FaceCount: 1}
		out.Message = describe.Stage5Prompt(describe.Stage5Input{Photos: []describe.Stage5Photo{example, example}})
	default:
		return PromptPreview{}, fmt.Errorf("unknown step %q", step)
	}
	return out, nil
}

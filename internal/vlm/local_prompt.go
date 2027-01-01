package vlm

import "cullsnap/internal/describe"

// localScorePrompts are the system and user prompts that the engines on this
// computer get to describe a photo. They always name the sharpness.
func localScorePrompts(req describe.ScoreRequest) (system, user string) {
	return describe.SystemPrompt(LocalInstructions(req.CustomInstructions)), describe.Stage4Prompt(describe.Stage4Input{
		Context:        req.Context,
		FaceCount:      req.FaceCount,
		SharpnessScore: req.Sharpness,
		SharpnessKnown: true,
	})
}

// localRankPrompts are describe.RankPrompts for the engines on this computer, which get
// only as much of the instructions as fits in their context.
func localRankPrompts(req describe.RankRequest) (system, user string) {
	req.CustomInstructions = LocalInstructions(req.CustomInstructions)
	return describe.RankPrompts(req, req.UseCase)
}

// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

// Verdict is the human-facing call the neural gate emits for one image.
type Verdict string

const (
	// VerdictF5Detected means the detector's P(stego) met or exceeded its
	// threshold under a reliable input.
	VerdictF5Detected Verdict = "F5_DETECTED"
	// VerdictClean means the detector ran and P(stego) was below threshold.
	VerdictClean Verdict = "CLEAN"
	// VerdictSkip means the image could not be analysed — smaller than the
	// 256x256-luma minimum (264 px with the Phase-2 crop margin) or undecodable.
	VerdictSkip Verdict = "SKIP"
	// VerdictArtifact is reserved for the Phase-2 recompression gate: a lossy
	// web re-save whose second compression makes F5 unreliable. It is never
	// returned by the Phase-1 detection-only pipeline.
	VerdictArtifact Verdict = "ARTIFACT"
)

// Verdict maps a threshold-applied detection Result to its F5_DETECTED / CLEAN
// call. SKIP and ARTIFACT are pipeline-level outcomes (too-small input, or the
// Phase-2 recompression gate), not Result states, so they are decided by the
// caller, not here.
func (r Result) Verdict() Verdict {
	if r.IsStego {
		return VerdictF5Detected
	}
	return VerdictClean
}

package rules

import (
	"fmt"
	"path"
	"strings"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// AttachmentDeliveryKind classifies the outcome of DecideAttachmentDelivery.
type AttachmentDeliveryKind string

const (
	// AttachmentDeliverAllowed indicates all attachments passed size and
	// capability checks and can be passed as typed InputParts.
	AttachmentDeliverAllowed AttachmentDeliveryKind = "allowed"
	// AttachmentRejectedTooLarge indicates one or more attachments exceed
	// per-file, per-image, total-message, or attachment-count bounds.
	AttachmentRejectedTooLarge AttachmentDeliveryKind = "rejected_too_large"
	// AttachmentRejectedUnsupportedImage indicates at least one image attachment
	// was supplied for a harness that does not support input.image.
	AttachmentRejectedUnsupportedImage AttachmentDeliveryKind = "rejected_unsupported_image"
	// AttachmentRejectedUnsupportedFile indicates at least one non-image file
	// attachment cannot be delivered because the harness does not support
	// artifact_ref and the file is not eligible for inline text fallback.
	AttachmentRejectedUnsupportedFile AttachmentDeliveryKind = "rejected_unsupported_file"
	// AttachmentRejectedInvalid indicates malformed attachment metadata.
	AttachmentRejectedInvalid AttachmentDeliveryKind = "rejected_invalid"
)

// AttachmentPlanMode indicates how an approved attachment is encoded into provider.InputPart.
type AttachmentPlanMode string

const (
	// AttachmentPlanArtifactRef passes the attachment as provider.InputArtifactRef (URI + MediaType).
	AttachmentPlanArtifactRef AttachmentPlanMode = "artifact_ref"
	// AttachmentPlanInlineText embeds a bounded text attachment as provider.InputContext.
	AttachmentPlanInlineText AttachmentPlanMode = "inline_text"
)

// AttachmentFact holds explicit metadata for one attachment being validated.
type AttachmentFact struct {
	ID        string
	FileName  string
	MediaType string
	SizeBytes int64
	Kind      AttachmentKind
	URI       string
	// InlineTextAvailable reports whether bounded UTF-8 text bytes are available
	// for inline fallback when a harness only accepts text parts.
	InlineTextAvailable bool
}

// AttachmentDeliveryFacts holds all inputs for DecideAttachmentDelivery.
type AttachmentDeliveryFacts struct {
	Attachments             []AttachmentFact
	TargetHarnessID         string
	ImageSupport            provider.SupportState
	ArtifactRefSupported    bool
	AllowTextInlineFallback bool
	MaxImageBytes           int64
	MaxFileBytes            int64
	MaxTotalBytes           int64
	MaxInlineTextBytes      int64
	MaxCount                int
}

// AttachmentPlanItem pairs an attachment ID with its decided delivery encoding.
type AttachmentPlanItem struct {
	AttachmentID string             `json:"attachment_id"`
	Mode         AttachmentPlanMode `json:"mode"`
}

// AttachmentDeliveryDecision is the deterministic result of DecideAttachmentDelivery.
type AttachmentDeliveryDecision struct {
	Kind             AttachmentDeliveryKind `json:"kind"`
	Reason           string                 `json:"reason"`
	UserFeedback     string                 `json:"user_feedback,omitempty"`
	Plan             []AttachmentPlanItem   `json:"plan,omitempty"`
	OversizedFiles   []string               `json:"oversized_files,omitempty"`
	UnsupportedFiles []string               `json:"unsupported_files,omitempty"`
}

var textExtensions = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".json": true, ".yaml": true, ".yml": true,
	".toml": true, ".xml": true, ".csv": true, ".tsv": true, ".log": true, ".diff": true, ".patch": true,
	".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".py": true, ".rs": true,
	".java": true, ".c": true, ".h": true, ".cpp": true, ".hpp": true, ".cs": true, ".rb": true,
	".sh": true, ".zsh": true, ".bash": true, ".sql": true, ".html": true, ".css": true, ".scss": true,
}

// ClassifyMediaType maps a MIME type and file name to an AttachmentKind.
func ClassifyMediaType(mediaType, fileName string) AttachmentKind {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if semi := strings.IndexByte(mt, ';'); semi >= 0 {
		mt = strings.TrimSpace(mt[:semi])
	}
	if strings.HasPrefix(mt, "image/") {
		return AttachmentImage
	}
	if strings.HasPrefix(mt, "text/") ||
		mt == "application/json" ||
		mt == "application/xml" ||
		mt == "application/yaml" ||
		mt == "application/x-yaml" ||
		mt == "application/javascript" ||
		mt == "application/typescript" {
		return AttachmentText
	}
	ext := strings.ToLower(path.Ext(strings.TrimSpace(fileName)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".avif":
		return AttachmentImage
	}
	if textExtensions[ext] {
		return AttachmentText
	}
	return AttachmentFile
}

// DecideAttachmentDelivery validates attachment count, size limits, and target
// harness image/artifact capabilities, returning actionable user feedback on rejection.
func DecideAttachmentDelivery(f AttachmentDeliveryFacts) AttachmentDeliveryDecision {
	if len(f.Attachments) == 0 {
		return AttachmentDeliveryDecision{
			Kind:   AttachmentDeliverAllowed,
			Reason: "no attachments supplied",
		}
	}

	maxCount := f.MaxCount
	if maxCount <= 0 {
		maxCount = DefaultMaxAttachmentsPerMessage
	}
	if len(f.Attachments) > maxCount {
		msg := fmt.Sprintf("too many attachments: %d supplied (maximum %d per message)", len(f.Attachments), maxCount)
		return AttachmentDeliveryDecision{
			Kind:         AttachmentRejectedTooLarge,
			Reason:       msg,
			UserFeedback: msg,
		}
	}

	maxImage := f.MaxImageBytes
	if maxImage <= 0 {
		maxImage = DefaultMaxImageBytes
	}
	maxFile := f.MaxFileBytes
	if maxFile <= 0 {
		maxFile = DefaultMaxFileBytes
	}
	maxTotal := f.MaxTotalBytes
	if maxTotal <= 0 {
		maxTotal = DefaultMaxTotalAttachmentBytes
	}
	maxInline := f.MaxInlineTextBytes
	if maxInline <= 0 {
		maxInline = DefaultMaxInlineTextBytes
	}

	var total int64
	var oversized []string
	var unsupportedImages []string
	var unsupportedFiles []string
	plan := make([]AttachmentPlanItem, 0, len(f.Attachments))

	for _, att := range f.Attachments {
		name := strings.TrimSpace(att.FileName)
		if strings.TrimSpace(att.ID) == "" || name == "" || strings.TrimSpace(att.URI) == "" {
			return AttachmentDeliveryDecision{
				Kind:         AttachmentRejectedInvalid,
				Reason:       "attachment requires non-empty id, file_name, and uri",
				UserFeedback: "Attachment metadata is incomplete (id, file name, and URI are required).",
			}
		}
		if att.SizeBytes < 0 {
			return AttachmentDeliveryDecision{
				Kind:         AttachmentRejectedInvalid,
				Reason:       fmt.Sprintf("attachment %q has negative size %d", name, att.SizeBytes),
				UserFeedback: fmt.Sprintf("Attachment %q has an invalid size.", name),
			}
		}
		kind := att.Kind
		if kind == "" {
			kind = ClassifyMediaType(att.MediaType, name)
		}
		if !ValidAttachmentKind(kind) {
			return AttachmentDeliveryDecision{
				Kind:         AttachmentRejectedInvalid,
				Reason:       fmt.Sprintf("attachment %q has invalid kind %q", name, kind),
				UserFeedback: fmt.Sprintf("Attachment %q has an unsupported attachment kind.", name),
			}
		}

		limit := maxFile
		if kind == AttachmentImage {
			limit = maxImage
		}
		if att.SizeBytes > limit {
			oversized = append(oversized, fmt.Sprintf("%s (%d bytes > limit %d bytes)", name, att.SizeBytes, limit))
		}
		total += att.SizeBytes

		switch kind {
		case AttachmentImage:
			if f.ImageSupport != provider.SupportSupported {
				unsupportedImages = append(unsupportedImages, name)
			} else {
				plan = append(plan, AttachmentPlanItem{AttachmentID: att.ID, Mode: AttachmentPlanArtifactRef})
			}
		case AttachmentText:
			if f.ArtifactRefSupported {
				plan = append(plan, AttachmentPlanItem{AttachmentID: att.ID, Mode: AttachmentPlanArtifactRef})
			} else if f.AllowTextInlineFallback && att.InlineTextAvailable && att.SizeBytes <= maxInline {
				plan = append(plan, AttachmentPlanItem{AttachmentID: att.ID, Mode: AttachmentPlanInlineText})
			} else {
				unsupportedFiles = append(unsupportedFiles, name)
			}
		default:
			if f.ArtifactRefSupported {
				plan = append(plan, AttachmentPlanItem{AttachmentID: att.ID, Mode: AttachmentPlanArtifactRef})
			} else {
				unsupportedFiles = append(unsupportedFiles, name)
			}
		}
	}

	if len(oversized) > 0 {
		msg := fmt.Sprintf("attachment size limit exceeded: %s", strings.Join(oversized, "; "))
		return AttachmentDeliveryDecision{
			Kind:           AttachmentRejectedTooLarge,
			Reason:         msg,
			UserFeedback:   msg,
			OversizedFiles: oversized,
		}
	}
	if total > maxTotal {
		msg := fmt.Sprintf("total attachment size %d bytes exceeds limit of %d bytes", total, maxTotal)
		return AttachmentDeliveryDecision{
			Kind:         AttachmentRejectedTooLarge,
			Reason:       msg,
			UserFeedback: msg,
		}
	}
	if len(unsupportedImages) > 0 {
		harness := strings.TrimSpace(f.TargetHarnessID)
		if harness == "" {
			harness = "the selected harness"
		}
		msg := fmt.Sprintf("harness %q does not support image attachments (input.image=%s); cannot send %s. Remove the image or switch the bot's local harness mapping to an image-capable harness.",
			harness, defaultSupportLabel(f.ImageSupport), strings.Join(unsupportedImages, ", "))
		return AttachmentDeliveryDecision{
			Kind:             AttachmentRejectedUnsupportedImage,
			Reason:           msg,
			UserFeedback:     msg,
			UnsupportedFiles: unsupportedImages,
		}
	}
	if len(unsupportedFiles) > 0 {
		harness := strings.TrimSpace(f.TargetHarnessID)
		if harness == "" {
			harness = "the selected harness"
		}
		msg := fmt.Sprintf("harness %q does not support artifact_ref file attachments (only inline text up to %d bytes is supported); cannot send %s.",
			harness, maxInline, strings.Join(unsupportedFiles, ", "))
		return AttachmentDeliveryDecision{
			Kind:             AttachmentRejectedUnsupportedFile,
			Reason:           msg,
			UserFeedback:     msg,
			UnsupportedFiles: unsupportedFiles,
		}
	}

	return AttachmentDeliveryDecision{
		Kind:   AttachmentDeliverAllowed,
		Reason: fmt.Sprintf("validated %d attachment(s) (%d bytes total)", len(plan), total),
		Plan:   plan,
	}
}

func defaultSupportLabel(s provider.SupportState) string {
	if s == "" {
		return string(provider.SupportUnknown)
	}
	return string(s)
}

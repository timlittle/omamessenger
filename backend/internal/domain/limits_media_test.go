package domain_test

// This file holds the CapMedia tests for a kind other than MediaLink,
// split out of limits_test.go to stay under its line limit (the same
// per-topic split limits_test.go's other sibling files already use).

import (
	"strings"
	"testing"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// TestCapMedia_BoundsTitleAndDescriptionForEveryKind confirms the
// title and description caps apply regardless of Kind, so a connector
// that tags a link preview with the wrong kind still gets them capped.
func TestCapMedia_BoundsTitleAndDescriptionForEveryKind(t *testing.T) {
	t.Parallel()

	media := &domain.Media{
		Kind:        domain.MediaFile,
		Title:       strings.Repeat("t", domain.MaxLinkPreviewFieldLength+10),
		Description: strings.Repeat("d", domain.MaxLinkPreviewDescriptionLength+10),
	}

	got := domain.CapMedia(media)
	if n := domain.UTF16Len(got.Title); n > domain.MaxLinkPreviewFieldLength {
		t.Errorf("title is %d units, want at most %d", n, domain.MaxLinkPreviewFieldLength)
	}
	if n := domain.UTF16Len(got.Description); n > domain.MaxLinkPreviewDescriptionLength {
		t.Errorf("description is %d units, want at most %d", n, domain.MaxLinkPreviewDescriptionLength)
	}
}

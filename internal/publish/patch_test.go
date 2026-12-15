// SPDX-License-Identifier: ISC

package publish

import (
	"testing"

	"fiatjaf.com/nostr/nip34"
)

func TestPatchSeriesRejectsInvalidUTF8BeforePublishing(t *testing.T) {
	patches := []string{"valid UTF-8", "invalid \xff"}
	_, err := PatchSeries(t.Context(), nil, nip34.Repository{}, nil, patches)
	if err == nil || err.Error() != "patch 2 contains invalid UTF-8" {
		t.Fatalf("PatchSeries error = %v", err)
	}
}

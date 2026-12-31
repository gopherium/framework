// SPDX-License-Identifier: Apache-2.0

package gonsole

import (
	"math"
	"testing"
)

func TestCheckRangeNamesTheCeilingForANumberTooLargeForAThirtyTwoBitInt(t *testing.T) {
	t.Parallel()

	l := limits{lowest: 3_000_000_000, highest: math.MaxInt32}

	err := l.checkRange(math.MaxInt32, true, "3000000000", wholeText)

	want := `must stand at or below 2147483647, got "3000000000"`
	if err == nil || err.Error() != want {
		t.Errorf("checkRange() = %v, want %s", err, want)
	}
}

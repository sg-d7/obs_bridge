package obs

import (
	"math"
	"testing"
)

func TestClampDb(t *testing.T) {
	for in, want := range map[float64]float64{
		math.Inf(-1): MinVolumeDb,
		-150:         MinVolumeDb,
		-100:         -100,
		-6.5:         -6.5,
		0:            0,
	} {
		if got := clampDb(in); got != want {
			t.Errorf("clampDb(%v) = %v, várt %v", in, got, want)
		}
	}
	if got := clampDb(math.NaN()); got != MinVolumeDb {
		t.Errorf("clampDb(NaN) = %v", got)
	}
}

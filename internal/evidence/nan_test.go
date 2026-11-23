package evidence_test

import "math"

// nan is a float json cannot hold.
func nan() float64 { return math.NaN() }

package wide

import (
	"math"
	"math/rand"
	"sort"
)

// Small statistics for the behaviour analyses (no dependencies): ranks,
// correlation, residuals after controls, a p-value, the
// Benjamini–Hochberg guard, a permutation test and change points.

// ranks are the average ranks of x (ties share the mean of their ranks),
// 1-based.
func ranks(x []float64) []float64 {
	idx := make([]int, len(x))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return x[idx[a]] < x[idx[b]] })
	out := make([]float64, len(x))
	for i := 0; i < len(idx); {
		j := i
		for j+1 < len(idx) && x[idx[j+1]] == x[idx[i]] {
			j++
		}
		r := float64(i+j)/2 + 1
		for k := i; k <= j; k++ {
			out[idx[k]] = r
		}
		i = j + 1
	}
	return out
}

func mean(x []float64) float64 {
	if len(x) == 0 {
		return math.NaN()
	}
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}

// sd is the sample standard deviation.
func sd(x []float64) float64 {
	if len(x) < 2 {
		return 0
	}
	m := mean(x)
	s := 0.0
	for _, v := range x {
		s += (v - m) * (v - m)
	}
	return math.Sqrt(s / float64(len(x)-1))
}

// pearson is the correlation of x and y (NaN when either is constant).
func pearson(x, y []float64) float64 {
	n := len(x)
	if n < 3 || len(y) != n {
		return math.NaN()
	}
	mx, my := mean(x), mean(y)
	var sxy, sxx, syy float64
	for i := 0; i < n; i++ {
		dx, dy := x[i]-mx, y[i]-my
		sxy += dx * dy
		sxx += dx * dx
		syy += dy * dy
	}
	if sxx <= 1e-12 || syy <= 1e-12 {
		return math.NaN()
	}
	return sxy / math.Sqrt(sxx*syy)
}

// spearman is Pearson's correlation of the ranks.
func spearman(x, y []float64) float64 { return pearson(ranks(x), ranks(y)) }

// residualise returns y minus its least-squares fit on an intercept and
// the control columns (each len(y) long), by modified Gram–Schmidt: a
// control that adds nothing new (constant, or a mix of earlier ones) is
// skipped, so collinear controls never break it.
func residualise(y []float64, controls [][]float64) []float64 {
	n := len(y)
	r := append([]float64(nil), y...)
	basis := [][]float64{}
	one := make([]float64, n)
	for i := range one {
		one[i] = 1
	}
	for _, c := range append([][]float64{one}, controls...) {
		q := append([]float64(nil), c...)
		for _, b := range basis {
			proj := dot(q, b)
			for i := range q {
				q[i] -= proj * b[i]
			}
		}
		norm := math.Sqrt(dot(q, q))
		if norm < 1e-9*math.Sqrt(float64(n)) {
			continue
		}
		for i := range q {
			q[i] /= norm
		}
		basis = append(basis, q)
		proj := dot(r, q)
		for i := range r {
			r[i] -= proj * q[i]
		}
	}
	return r
}

func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

// corrP is the two-sided p-value of a correlation r over n pairs after k
// controls, by Fisher's z (z = atanh(r)·√(n−3−k), normal).
func corrP(r float64, n, k int) float64 {
	df := float64(n - 3 - k)
	if df < 1 || math.IsNaN(r) {
		return 1
	}
	if r >= 1 {
		r = 1 - 1e-12
	}
	if r <= -1 {
		r = -1 + 1e-12
	}
	z := math.Atanh(r) * math.Sqrt(df)
	return math.Erfc(math.Abs(z) / math.Sqrt2)
}

// bhAdjust are Benjamini–Hochberg q-values of p: a test passes at false
// discovery rate α when its q ≤ α.
func bhAdjust(p []float64) []float64 {
	m := len(p)
	idx := make([]int, m)
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool { return p[idx[a]] < p[idx[b]] })
	q := make([]float64, m)
	prev := 1.0
	for k := m - 1; k >= 0; k-- {
		v := p[idx[k]] * float64(m) / float64(k+1)
		if v < prev {
			prev = v
		}
		q[idx[k]] = math.Min(prev, 1)
	}
	return q
}

// permP is a two-sided permutation test of the difference in means of a
// and b: the share of random relabellings (iters of them, with a fixed
// seed so the answer never changes) whose difference is at least as large,
// counting the observed one.
func permP(a, b []float64, iters int) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 1
	}
	obs := math.Abs(mean(a) - mean(b))
	all := append(append([]float64(nil), a...), b...)
	rng := rand.New(rand.NewSource(1))
	hit := 0
	na := len(a)
	total := 0.0
	for _, v := range all {
		total += v
	}
	for it := 0; it < iters; it++ {
		rng.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		sa := 0.0
		for _, v := range all[:na] {
			sa += v
		}
		d := math.Abs(sa/float64(na) - (total-sa)/float64(len(all)-na))
		if d >= obs-1e-12 {
			hit++
		}
	}
	return float64(hit+1) / float64(iters+1)
}

// cohenD is the difference of means in pooled standard deviations.
func cohenD(a, b []float64) float64 {
	na, nb := float64(len(a)), float64(len(b))
	if na < 2 || nb < 2 {
		return math.NaN()
	}
	sa, sb := sd(a), sd(b)
	pooled := math.Sqrt(((na-1)*sa*sa + (nb-1)*sb*sb) / (na + nb - 2))
	if pooled == 0 {
		return math.NaN()
	}
	return (mean(a) - mean(b)) / pooled
}

func median(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := append([]float64(nil), x...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// changePoints finds where the mean of x shifts, by binary segmentation:
// a segment is split at the point that lowers the squared error most, when
// that gain beats the penalty 3·σ²·ln(n) (σ, the noise, from the median
// absolute difference of neighbours, so a shift itself does not inflate
// it), and no part is shorter than minSeg. It returns the indices where a
// new segment begins, in order (at most maxCP).
func changePoints(x []float64, minSeg, maxCP int) []int {
	n := len(x)
	if n < 2*minSeg {
		return nil
	}
	diffs := make([]float64, n-1)
	for i := 1; i < n; i++ {
		diffs[i-1] = math.Abs(x[i] - x[i-1])
	}
	sigma := median(diffs) / (0.6745 * math.Sqrt2)
	if sigma <= 0 {
		sigma = sd(x) / 2
	}
	if sigma <= 0 {
		return nil
	}
	pen := 3 * sigma * sigma * math.Log(float64(n))
	cs, cs2 := make([]float64, n+1), make([]float64, n+1)
	for i, v := range x {
		cs[i+1] = cs[i] + v
		cs2[i+1] = cs2[i] + v*v
	}
	cost := func(a, b int) float64 { // squared error of x[a:b] around its mean
		s, s2, k := cs[b]-cs[a], cs2[b]-cs2[a], float64(b-a)
		return s2 - s*s/k
	}
	var cps []int
	type seg struct{ a, b int }
	stack := []seg{{0, n}}
	for len(stack) > 0 && len(cps) < maxCP {
		sg := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		best, at := 0.0, -1
		whole := cost(sg.a, sg.b)
		for t := sg.a + minSeg; t <= sg.b-minSeg; t++ {
			if g := whole - cost(sg.a, t) - cost(t, sg.b); g > best {
				best, at = g, t
			}
		}
		if at < 0 || best <= pen {
			continue
		}
		cps = append(cps, at)
		stack = append(stack, seg{sg.a, at}, seg{at, sg.b})
	}
	sort.Ints(cps)
	return cps
}

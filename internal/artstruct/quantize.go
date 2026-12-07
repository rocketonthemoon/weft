package artstruct

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type rgbSample struct {
	R, G, B float64
}

type labColor struct {
	L, A, B float64
}

type histBin struct {
	R, G, B float64
	Lab     labColor
	Weight  float64
}

func parseHexRGB(raw string) (rgbSample, bool) {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return rgbSample{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return rgbSample{}, false
	}
	return rgbSample{
		R: float64((v >> 16) & 0xff),
		G: float64((v >> 8) & 0xff),
		B: float64(v & 0xff),
	}, true
}

func rgbToHex(c rgbSample) string {
	return fmt.Sprintf("#%02x%02x%02x", clampU8(c.R), clampU8(c.G), clampU8(c.B))
}

func srgbCompToLinear(c float64) float64 {
	v := c / 255.0
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func rgbToLab(c rgbSample) labColor {
	rl := srgbCompToLinear(c.R)
	gl := srgbCompToLinear(c.G)
	bl := srgbCompToLinear(c.B)

	// Observer = 2°, Illuminant = D65
	x := (0.4124564*rl + 0.3575761*gl + 0.1804375*bl) / 0.95047
	y := (0.2126729*rl + 0.7151522*gl + 0.0721750*bl) / 1.00000
	z := (0.0193339*rl + 0.1191920*gl + 0.9503041*bl) / 1.08883

	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116.0
	}
	fx, fy, fz := f(x), f(y), f(z)
	return labColor{
		L: 116.0*fy - 16.0,
		A: 500.0 * (fx - fy),
		B: 200.0 * (fy - fz),
	}
}

func labDist2(a, b labColor) float64 {
	dl := a.L - b.L
	da := a.A - b.A
	db := a.B - b.B
	return dl*dl + da*da + db*db
}

// buildWeightedHistogram quantizes foreground pixels into 6-bit-per-channel sRGB buckets
// so flat vector fills dominate over 1px anti-aliased transition fringes and faint watermarks.
func buildWeightedHistogram(rgb []rgbSample, isBg []bool) ([]histBin, float64) {
	type acc struct {
		sumR, sumG, sumB float64
		count            float64
	}
	buckets := make(map[uint32]*acc, 1024)
	totalW := 0.0
	for i, p := range rgb {
		if isBg[i] {
			continue
		}
		qr := uint32(clampU8(p.R) >> 2)
		qg := uint32(clampU8(p.G) >> 2)
		qb := uint32(clampU8(p.B) >> 2)
		key := (qr << 12) | (qg << 6) | qb
		b := buckets[key]
		if b == nil {
			b = &acc{}
			buckets[key] = b
		}
		b.sumR += p.R
		b.sumG += p.G
		b.sumB += p.B
		b.count += 1.0
		totalW += 1.0
	}
	bins := make([]histBin, 0, len(buckets))
	for _, b := range buckets {
		r := b.sumR / b.count
		g := b.sumG / b.count
		bl := b.sumB / b.count
		bins = append(bins, histBin{
			R:      r,
			G:      g,
			B:      bl,
			Lab:    rgbToLab(rgbSample{R: r, G: g, B: bl}),
			Weight: b.count,
		})
	}
	sort.Slice(bins, func(i, j int) bool {
		if bins[i].Weight != bins[j].Weight {
			return bins[i].Weight > bins[j].Weight
		}
		return bins[i].Lab.L < bins[j].Lab.L
	})
	return bins, totalW
}

// autoDetectFlatColorCount estimates distinct flat fills on clean vector-like art using perceptual ΔE peaks.
func autoDetectFlatColorCount(bins []histBin, totalW float64) int {
	if len(bins) == 0 || totalW <= 0 {
		return 6
	}
	var peaks []labColor
	covered := 0.0
	minPeakW := math.Max(2.0, totalW*0.0012)
	const mergeDist2 = 12.0 * 12.0 // ΔE ~ 12 separates genuine flat colors from AA halos
	for _, b := range bins {
		if b.Weight < minPeakW && len(peaks) >= 4 {
			break
		}
		near := false
		for _, pk := range peaks {
			if labDist2(b.Lab, pk) < mergeDist2 {
				near = true
				break
			}
		}
		if !near {
			peaks = append(peaks, b.Lab)
			if len(peaks) >= 32 {
				break
			}
		}
		covered += b.Weight
		if covered/totalW >= 0.96 && len(peaks) >= 2 && b.Weight < totalW*0.004 {
			break
		}
	}
	if len(peaks) < 2 {
		return 2
	}
	if len(peaks) > 32 {
		return 32
	}
	return len(peaks)
}

func weightedLabKMeans(bins []histBin, totalW float64, k int) []rgbSample {
	if len(bins) == 0 {
		return []rgbSample{{R: 17, G: 17, B: 17}}
	}
	if k <= 1 {
		var sr, sg, sb, sw float64
		for _, b := range bins {
			sr += b.R * b.Weight
			sg += b.G * b.Weight
			sb += b.B * b.Weight
			sw += b.Weight
		}
		if sw <= 0 {
			return []rgbSample{{R: 17, G: 17, B: 17}}
		}
		return []rgbSample{{R: sr / sw, G: sg / sw, B: sb / sw}}
	}
	if len(bins) <= k {
		out := make([]rgbSample, len(bins))
		for i, b := range bins {
			out[i] = rgbSample{R: b.R, G: b.G, B: b.B}
		}
		return out
	}

	type centroid struct {
		rgb rgbSample
		lab labColor
	}
	centroids := make([]centroid, 0, k)

	// Seed 1: darkest significant bucket (preserves crisp ink outlines reliably without snapping to 1px specks).
	sigMinW := math.Max(1.0, totalW*0.0005)
	darkIdx := 0
	bestL := math.MaxFloat64
	for i, b := range bins {
		if b.Weight < sigMinW && i > 0 {
			continue
		}
		if b.Lab.L < bestL {
			bestL = b.Lab.L
			darkIdx = i
		}
	}
	centroids = append(centroids, centroid{
		rgb: rgbSample{R: bins[darkIdx].R, G: bins[darkIdx].G, B: bins[darkIdx].B},
		lab: bins[darkIdx].Lab,
	})

	// Subsequent seeds: weighted farthest-point in CIELAB so dominant flat regions beat faint AA outliers.
	for len(centroids) < k {
		farIdx := 0
		bestScore := -1.0
		for i, b := range bins {
			minD2 := math.MaxFloat64
			for _, c := range centroids {
				if d2 := labDist2(b.Lab, c.lab); d2 < minD2 {
					minD2 = d2
				}
			}
			// Weight gently by sqrt(bucketWeight) so real fills beat 1px JPEG/AA noise while still finding small vivid accents.
			score := minD2 * math.Sqrt(b.Weight)
			if score > bestScore {
				bestScore = score
				farIdx = i
			}
		}
		centroids = append(centroids, centroid{
			rgb: rgbSample{R: bins[farIdx].R, G: bins[farIdx].G, B: bins[farIdx].B},
			lab: bins[farIdx].Lab,
		})
	}

	assign := make([]int, len(bins))
	for iter := 0; iter < 12; iter++ {
		changed := false
		sumR := make([]float64, k)
		sumG := make([]float64, k)
		sumB := make([]float64, k)
		sumW := make([]float64, k)

		for i, b := range bins {
			best := 0
			bestD2 := math.MaxFloat64
			for ci, c := range centroids {
				if d2 := labDist2(b.Lab, c.lab); d2 < bestD2 {
					bestD2 = d2
					best = ci
				}
			}
			if assign[i] != best {
				assign[i] = best
				changed = true
			}
			w := b.Weight
			sumR[best] += b.R * w
			sumG[best] += b.G * w
			sumB[best] += b.B * w
			sumW[best] += w
		}

		for ci := 0; ci < k; ci++ {
			if sumW[ci] > 0 {
				r := rgbSample{R: sumR[ci] / sumW[ci], G: sumG[ci] / sumW[ci], B: sumB[ci] / sumW[ci]}
				centroids[ci] = centroid{rgb: r, lab: rgbToLab(r)}
			}
		}
		if iter > 0 && !changed {
			break
		}
	}

	out := make([]rgbSample, 0, len(centroids))
	for _, c := range centroids {
		out = append(out, c.rgb)
	}
	return out
}

// despeckleLabels removes tiny isolated anti-aliasing or watermark specks (< minIslandPx)
// by absorbing them into their dominant 5x5 neighbor label while preserving dark ink strokes and crisp high-contrast accents.
func despeckleLabels(labels []int, rgb []rgbSample, centroidsLab []labColor, w, h, minIslandPx int) {
	if minIslandPx <= 1 || len(labels) != w*h {
		return
	}
	nPix := w * h
	visited := make([]bool, nPix)
	queue := make([]int, 0, 64)
	comp := make([]int, 0, 64)
	updates := make([]struct {
		idx int
		lbl int
	}, 0, 128)

	for start := 0; start < nPix; start++ {
		lbl := labels[start]
		if lbl < 0 || visited[start] {
			continue
		}
		visited[start] = true
		comp = comp[:0]
		queue = queue[:0]
		queue = append(queue, start)

		var sumR, sumG, sumB float64
		for qh := 0; qh < len(queue); qh++ {
			cur := queue[qh]
			comp = append(comp, cur)
			p := rgb[cur]
			sumR += p.R
			sumG += p.G
			sumB += p.B
			if len(comp) >= minIslandPx*2 && qh > 16 {
				// Early exit marking: already large enough to keep intact once flood-fill finishes marking visited.
			}
			cx, cy := cur%w, cur/w
			for dy := -1; dy <= 1; dy++ {
				ny := cy + dy
				if ny < 0 || ny >= h {
					continue
				}
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx := cx + dx
					if nx < 0 || nx >= w {
						continue
					}
					ni := ny*w + nx
					if !visited[ni] && labels[ni] == lbl {
						visited[ni] = true
						queue = append(queue, ni)
					}
				}
			}
		}

		if len(comp) >= minIslandPx {
			continue
		}

		cnt := float64(len(comp))
		avgRGB := rgbSample{R: sumR / cnt, G: sumG / cnt, B: sumB / cnt}
		avgLum := 0.299*avgRGB.R + 0.587*avgRGB.G + 0.114*avgRGB.B
		// Preserve crisp thin dark ink details if at least 2 pixels or deep dark stroke.
		if avgLum < 72 && len(comp) >= 2 {
			continue
		}

		// Inspect 5x5 external neighborhood around the component pixels.
		neighCounts := make(map[int]int, 8)
		for _, idx := range comp {
			cx, cy := idx%w, idx/w
			for dy := -2; dy <= 2; dy++ {
				ny := cy + dy
				if ny < 0 || ny >= h {
					continue
				}
				for dx := -2; dx <= 2; dx++ {
					nx := cx + dx
					if nx < 0 || nx >= w {
						continue
					}
					nl := labels[ny*w+nx]
					if nl != lbl {
						neighCounts[nl]++
					}
				}
			}
		}
		if len(neighCounts) == 0 {
			continue
		}
		bestNeigh := -1
		bestCnt := -1
		for nl, nc := range neighCounts {
			if nc > bestCnt {
				bestCnt = nc
				bestNeigh = nl
			}
		}
		// Preserve sharp high-contrast multi-pixel highlights (e.g. eye glints) against flat surrounds.
		if len(comp) >= 2 && bestNeigh >= 0 && bestNeigh < len(centroidsLab) {
			compLab := rgbToLab(avgRGB)
			if labDist2(compLab, centroidsLab[bestNeigh]) > 42.0*42.0 {
				continue
			}
		}
		for _, idx := range comp {
			updates = append(updates, struct {
				idx int
				lbl int
			}{idx: idx, lbl: bestNeigh})
		}
	}

	for _, u := range updates {
		labels[u.idx] = u.lbl
	}
}

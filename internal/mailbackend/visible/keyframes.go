// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"cmp"
	"slices"
	"strings"
)

// keyframeStop is one @keyframes step at percentage pct (0..100).
type keyframeStop struct {
	pct   float64
	decls []decl
}

// parseKeyframes parses @keyframes blocks, expands comma-separated stop lists
// (mapping from=0% and to=100%), and returns stops stably sorted ascending by
// percentage so ties preserve source order.
func parseKeyframes(body string) []keyframeStop {
	var stops []keyframeStop
	for i := 0; i < len(body); {
		if cssSpace(body[i]) || body[i] == commentMark[0] {
			i++
			continue
		}
		open, block := preludeEnd(body, i, false)
		if !block {
			break
		}
		end := blockEnd(body, open)
		pre := body[i:open]
		inner := body[open+1 : end]
		i = end + 1

		pcts := parseKeyframeSelectors(pre)
		if len(pcts) == 0 {
			continue
		}
		decls := parseDecls(inner, nil)
		for _, pct := range pcts {
			stops = append(stops, keyframeStop{pct: pct, decls: decls})
		}
	}
	slices.SortStableFunc(stops, func(a, b keyframeStop) int {
		return cmp.Compare(a.pct, b.pct)
	})
	return stops
}

// parseKeyframeSelectors parses a comma-separated list of keyframe stops.
func parseKeyframeSelectors(pre string) []float64 {
	list, ok := commaList(asciiLower(cssTrim(spaced(pre))))
	if !ok {
		return nil
	}
	var out []float64
	for _, s := range list {
		pct, ok := parseKeyframePct(s)
		if !ok {
			return nil
		}
		out = append(out, pct)
	}
	return out
}

// parseKeyframePct maps from->0, to->100, and <number>% in [0, 100].
func parseKeyframePct(s string) (float64, bool) {
	switch s {
	case "from":
		return 0, true
	case "to":
		return 100, true
	}
	num, ok := strings.CutSuffix(s, "%")
	if !ok || num == "" {
		return 0, false
	}
	v, ok := cssNumber(num)
	if !ok || v < 0 || v > 100 {
		return 0, false
	}
	return v, true
}

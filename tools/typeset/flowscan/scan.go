package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Severity string

const (
	SeverityHard   Severity = "hard_error"
	SeverityReview Severity = "review"
)

type Issue struct {
	Severity  Severity `json:"severity"`
	Category  string   `json:"category"`
	Path      string   `json:"path"`
	Line      int      `json:"line"`
	MeasureMM float64  `json:"measure_mm"`
	Text      string   `json:"text"`
}

type ScanResult struct {
	Issues    []Issue
	Scanned   bool
	DrawCount int
}

func (r ScanResult) HardErrors() []Issue {
	var out []Issue
	for _, issue := range r.Issues {
		if issue.Severity == SeverityHard {
			out = append(out, issue)
		}
	}
	return out
}

func scanSource(sourcePath, src string) ScanResult {
	var result ScanResult
	re := regexp.MustCompile(`(?s)\\begin\{tikzpicture\}.*?\\end\{tikzpicture\}`)
	for _, loc := range re.FindAllStringIndex(src, -1) {
		block := src[loc[0]:loc[1]]
		if !isFlowSource(block) {
			continue
		}
		part := scanFlowBlock(sourcePath, block)
		offset := lineNumber(src, loc[0]) - 1
		for i := range part.Issues {
			part.Issues[i].Line += offset
		}
		result.Scanned = true
		result.DrawCount += part.DrawCount
		result.Issues = append(result.Issues, part.Issues...)
	}
	result.Issues = dedupeIssues(result.Issues)
	return result
}

func scanFlowBlock(sourcePath, src string) ScanResult {
	result := ScanResult{}
	result.Scanned = true
	styles := parseStyles(src)
	scaleX, scaleY := parseScales(src)
	nodes, coords := parseNodes(src, styles, scaleX, scaleY)
	paths := collectPaths(src, styles)
	unsupportedPicture := pictureUsesUnsupportedTransform(src)
	result.DrawCount = len(paths)
	var segments []segment
	var arrowTips []tip
	var geometries []pathGeometry
	var unresolvedPaths []collectedPath
	for _, path := range paths {
		path.path = sourcePath
		if unsupportedPicture {
			path.unresolved = true
			path.reason = "tikzpicture uses unsupported transform/scale geometry"
		}
		if path.unresolved {
			unresolvedPaths = append(unresolvedPaths, path)
			result.Issues = append(result.Issues, reviewIssue(path.path, path.line, "flow_unresolved_geometry", 0, path.reason))
			continue
		}
		points := make([]Point, 0, len(path.exprs))
		ok := true
		for _, expr := range path.exprs {
			p, exists := resolvePoint(expr, nodes, coords, scaleX, scaleY)
			if !exists {
				ok = false
				break
			}
			points = append(points, p)
		}
		if !ok || len(points) < 2 {
			unresolvedPaths = append(unresolvedPaths, path)
			result.Issues = append(result.Issues, reviewIssue(path.path, path.line, "flow_unresolved_geometry", 0, "path contains an unresolved coordinate"))
			continue
		}
		geometries = append(geometries, pathGeometry{path: path, points: points})
		refs := pathNodeRefs(path.exprs, nodes)
		for i := 0; i+1 < len(points); i++ {
			segments = append(segments, segment{a: points[i], b: points[i+1], path: path.path, line: path.line, endpointA: path.exprs[i], endpointB: path.exprs[i+1], nodeRefs: refs})
		}
		if path.arrow && len(points) > 1 {
			last := points[len(points)-1]
			if bend := lastBendIndex(points); bend >= 0 {
				measure := distance(points[bend], last)
				if measure < 3.0-1e-7 {
					result.Issues = append(result.Issues, Issue{Severity: SeverityHard, Category: "flow_short_final_segment", Path: path.path, Line: path.line, MeasureMM: measure, Text: fmt.Sprintf("final arrow segment is %.3f mm; minimum is 3.0 mm", measure)})
				}
			}
			arrowTips = append(arrowTips, tip{p: last, prev: points[len(points)-2], expr: path.exprs[len(path.exprs)-1], path: path.path, line: path.line})
		}
	}

	for _, seg := range segments {
		for name, node := range nodes {
			if !node.rectangle || !node.sized {
				continue
			}
			if contains(seg.nodeRefs, name) || attachedToNode(seg.a, seg.endpointA, name, node) || attachedToNode(seg.b, seg.endpointB, name, node) {
				continue
			}
			clearance := segmentRectDistance(seg.a, seg.b, node.rect)
			if clearance < 2.5-1e-7 {
				result.Issues = append(result.Issues, Issue{Severity: SeverityHard, Category: "flow_non_target_clearance", Path: seg.path, Line: seg.line, MeasureMM: clearance, Text: fmt.Sprintf("line-to-node clearance is %.3f mm; minimum is 2.5 mm near %s", clearance, name)})
			}
		}
	}

	// An arrowhead must remain at the end of its visible directed path. A
	// same-line continuation in the same direction in a separate draw is
	// therefore a hard error; a turn or orthogonal branch is independent.
	for _, at := range arrowTips {
		for _, geometry := range geometries {
			if geometry.path.arrow || len(geometry.points) < 2 || !samePoint(geometry.points[0], at.p) {
				continue
			}
			continuation := geometry.points[1]
			if distance(at.p, continuation) <= 1e-9 || !collinear(at.prev, at.p, continuation) || !sameDirection(at.prev, at.p, continuation) {
				continue
			}
			measure := distance(at.p, continuation)
			result.Issues = append(result.Issues, Issue{Severity: SeverityHard, Category: "flow_arrow_before_visible_endpoint", Path: geometry.path.path, Line: geometry.path.line, MeasureMM: measure, Text: fmt.Sprintf("plain continuation starts at arrow tip and extends %.3f mm on the same line", measure)})
		}
		for _, seg := range segments {
			if samePoint(seg.a, at.p) || samePoint(seg.b, at.p) || !pointOnSegment(at.p, seg.a, seg.b) || !collinear(seg.a, at.p, seg.b) {
				continue
			}
			measure := math.Min(distance(at.p, seg.a), distance(at.p, seg.b))
			result.Issues = append(result.Issues, reviewIssue(seg.path, seg.line, "flow_arrow_on_straight_path", measure, fmt.Sprintf("arrow tip lies %.3f mm inside another straight path", measure)))
		}
	}

	// Unsupported geometry cannot be measured, but a matching terminal
	// coordinate still gives a useful review signal instead of silently
	// dropping the cross-draw check.
	for _, at := range arrowTips {
		for _, path := range unresolvedPaths {
			if path.arrow || len(path.exprs) < 2 || !sameCoordinateExpr(path.exprs[0], at.expr, at.p, nodes, coords, scaleX, scaleY) {
				continue
			}
			result.Issues = append(result.Issues, reviewIssue(path.path, path.line, "flow_arrow_before_visible_endpoint", 0, "plain continuation starts at an arrow tip, but its geometry is unresolved"))
		}
	}

	// Count distinct arrow tips at each parsed intersection.
	for i := range arrowTips {
		count := 1
		sameDirectionArrow := false
		for j := i + 1; j < len(arrowTips); j++ {
			if distance(arrowTips[i].p, arrowTips[j].p) < 1e-6 {
				count++
				if sameIncomingDirection(arrowTips[i].prev, arrowTips[i].p, arrowTips[j].prev) {
					sameDirectionArrow = true
				}
			}
		}
		if count > 1 {
			severity := SeverityReview
			if sameDirectionArrow {
				severity = SeverityHard
			}
			result.Issues = append(result.Issues, Issue{Severity: severity, Category: "flow_multiple_arrowheads_at_junction", Path: arrowTips[i].path, Line: arrowTips[i].line, MeasureMM: 0, Text: fmt.Sprintf("%d arrowheads terminate at one parsed junction", count)})
		}
	}
	result.Issues = dedupeIssues(result.Issues)
	return result
}

func lastBendIndex(points []Point) int {
	for i := len(points) - 1; i >= 2; i-- {
		if nonCollinear(points[i-2], points[i-1], points[i]) {
			return i - 1
		}
	}
	return -1
}

type Point struct{ x, y float64 }
type Rect struct{ minX, minY, maxX, maxY float64 }
type nodeInfo struct {
	name, text string
	p          Point
	rect       Rect
	rectangle  bool
	sized      bool
}
type segment struct {
	a, b                 Point
	path                 string
	line                 int
	endpointA, endpointB string
	nodeRefs             []string
}
type tip struct {
	p    Point
	prev Point
	expr string
	path string
	line int
}
type pathGeometry struct {
	path   collectedPath
	points []Point
}
type collectedPath struct {
	path, reason string
	line         int
	exprs        []string
	arrow        bool
	unresolved   bool
}

func parseScales(src string) (float64, float64) {
	sx, sy := 10.0, 10.0
	m := regexp.MustCompile(`(?s)\\begin\{tikzpicture\}(?:\[([^]]*)\])?`).FindStringSubmatch(src)
	if len(m) < 2 {
		return sx, sy
	}
	opts := m[1]
	for _, part := range strings.Split(opts, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		v := strings.TrimSpace(strings.TrimSuffix(kv[1], "cm"))
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(kv[0]) {
		case "x":
			sx = n * 10
		case "y":
			sy = n * 10
		case "scale":
			sx, sy = 10*n, 10*n
		}
	}
	return sx, sy
}

func pictureUsesUnsupportedTransform(src string) bool {
	m := regexp.MustCompile(`(?s)\\begin\{tikzpicture\}(?:\[([^]]*)\])?`).FindStringSubmatch(src)
	if len(m) < 2 {
		return false
	}
	opts := strings.ToLower(m[1])
	if strings.Contains(opts, "transform") || regexp.MustCompile(`(^|,)\s*(?:scale|xscale|yscale)\s*=`).MatchString(opts) {
		return true
	}
	scope := regexp.MustCompile(`(?s)\\begin\{scope\}\s*\[([^]]*)\]`).FindAllStringSubmatch(src, -1)
	for _, m := range scope {
		if regexp.MustCompile(`(?:^|[\s,\[{])(?:scale|xscale|yscale|shift|rotate|transform)\s*=`).MatchString(strings.ToLower(m[1])) {
			return true
		}
	}
	return false
}

func isFlowSource(src string) bool {
	var clean strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if i := strings.Index(line, "%"); i >= 0 {
			line = line[:i]
		}
		clean.WriteString(line)
		clean.WriteByte('\n')
	}
	src = clean.String()
	re := regexp.MustCompile(`(?s)\\begin\{tikzpicture\}.*?\\end\{tikzpicture\}`)
	for _, block := range re.FindAllString(src, -1) {
		if strings.Contains(block, "开始") && strings.Contains(block, "结束") && regexp.MustCompile(`\\(?:draw|path)\b`).MatchString(block) {
			return true
		}
	}
	return false
}

func parseStyles(src string) map[string]string {
	styles := map[string]string{}
	re := regexp.MustCompile(`([A-Za-z][A-Za-z0-9_-]*)\s*/\.style\s*=\s*\{`)
	for _, loc := range re.FindAllStringSubmatchIndex(src, -1) {
		name, open := src[loc[2]:loc[3]], loc[1]-1
		depth := 0
		for i := open; i < len(src); i++ {
			if src[i] == '{' {
				depth++
			} else if src[i] == '}' {
				depth--
				if depth == 0 {
					styles[name] = src[open+1 : i]
					break
				}
			}
		}
	}
	return styles
}

func parseNodes(src string, styles map[string]string, sx, sy float64) (map[string]nodeInfo, map[string]Point) {
	nodes := map[string]nodeInfo{}
	coords := map[string]Point{}
	re := regexp.MustCompile(`(?s)\\node\s*(?:\[([^]]*)\])?\s*(?:\(([A-Za-z0-9_:-]+)\))?\s*at\s*\(([^)]*)\)\s*\{([^}]*)\}`)
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		if m[2] == "" {
			continue
		}
		p, ok := numericPoint(m[3], sx, sy)
		if !ok {
			continue
		}
		opts := expandStyleOptions(m[1], styles)
		w, h := 10.0, 10.0
		if v, ok := optionLength(opts, "minimum width"); ok {
			w = v
		}
		if v, ok := optionLength(opts, "minimum height"); ok {
			h = v
		}
		sized := strings.Contains(opts, "minimum width") && strings.Contains(opts, "minimum height")
		rect := strings.Contains(opts, "rectangle") || strings.Contains(opts, "flowbox") || (strings.Contains(opts, "draw") && sized)
		for _, shape := range []string{"diamond", "trapezium", "circle", "ellipse"} {
			if strings.Contains(opts, shape) {
				rect = false
			}
		}
		nodes[m[2]] = nodeInfo{name: m[2], text: m[4], p: p, rect: Rect{p.x - w/2, p.y - h/2, p.x + w/2, p.y + h/2}, rectangle: rect, sized: sized}
	}
	coordRE := regexp.MustCompile(`\\coordinate\s*\(([A-Za-z0-9_:-]+)\)\s*at\s*\(([^)]*)\)`)
	for _, m := range coordRE.FindAllStringSubmatch(src, -1) {
		if p, ok := numericPoint(m[2], sx, sy); ok {
			coords[m[1]] = p
		}
	}
	for name, n := range nodes {
		coords[name] = n.p
	}
	return nodes, coords
}

func expandStyleOptions(opts string, styles map[string]string) string {
	seen := map[string]bool{}
	var expand func(string) string
	expand = func(in string) string {
		parts := []string{in}
		for _, raw := range strings.Split(in, ",") {
			name := strings.TrimSpace(raw)
			if def, ok := styles[name]; ok && !seen[name] {
				seen[name] = true
				parts = append(parts, expand(def))
			}
		}
		return strings.Join(parts, ",")
	}
	return expand(opts)
}

func optionLength(opts, key string) (float64, bool) {
	re := regexp.MustCompile(regexp.QuoteMeta(key) + `\s*=\s*([-+]?(?:\d+(?:\.\d*)?|\.\d+))\s*(cm|mm)?`)
	m := re.FindStringSubmatch(opts)
	if len(m) == 0 {
		return 0, false
	}
	n, _ := strconv.ParseFloat(m[1], 64)
	if m[2] == "cm" || m[2] == "" {
		n *= 10
	}
	return n, true
}

func collectPaths(src string, styles map[string]string) []collectedPath {
	var paths []collectedPath
	for pos := 0; pos < len(src); {
		rel := regexp.MustCompile(`\\(?:draw|path)\b`).FindStringIndex(src[pos:])
		if rel == nil {
			break
		}
		start := pos + rel[0]
		end := findBalancedSemicolon(src, start)
		if end < 0 {
			paths = append(paths, collectedPath{path: "source", line: lineNumber(src, start), unresolved: true, reason: "unterminated draw/path command"})
			break
		}
		cmd := src[start : end+1]
		line := lineNumber(src, start)
		isPath := strings.HasPrefix(cmd, `\path`)
		body := strings.TrimSpace(strings.TrimSuffix(cmd[len(`\draw`):], ";"))
		if isPath {
			body = strings.TrimSpace(strings.TrimSuffix(cmd[len(`\path`):], ";"))
		}
		opts := ""
		if strings.HasPrefix(body, "[") {
			if close := strings.Index(body, "]"); close >= 0 {
				opts, body = body[1:close], strings.TrimSpace(body[close+1:])
			}
		}
		if isPath && (!hasArrow(opts, styles) || !strings.Contains(body, "--")) {
			pos = end + 1
			continue
		}
		unresolved, reason := unresolvedPath(body)
		if !unresolved && optionHasUnknownStyle(opts, styles) {
			unresolved, reason = true, "path uses an unresolved TikZ style"
		}
		exprs := coordinateExprs(body)
		paths = append(paths, collectedPath{path: "source", line: line, exprs: exprs, arrow: hasArrow(opts, styles), unresolved: unresolved, reason: reason})
		pos = end + 1
	}
	return paths
}

func findBalancedSemicolon(src string, start int) int {
	brace, bracket, paren := 0, 0, 0
	for i := start; i < len(src); i++ {
		switch src[i] {
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case ';':
			if brace == 0 && bracket == 0 && paren == 0 {
				return i
			}
		}
	}
	return -1
}

func unresolvedPath(body string) (bool, string) {
	checks := []string{"bend", "to[", " to ", "curve", "controls", "..", "transform", "scale=", "xscale=", "yscale=", "++(", "++ (", "+(", "+ (", "calc", "$(", "cycle", "rectangle", "arc", "grid", "parabola", "plot", "sin", "cos", "decorate", "edge", "\\macro"}
	for _, s := range checks {
		if strings.Contains(body, s) {
			return true, "path uses unsupported TikZ geometry (to/bend/curve/transform/macro)"
		}
	}
	if topLevelOperator(body, "|-") || topLevelOperator(body, "-|") {
		return true, "path uses unsupported top-level orthogonal operator"
	}
	stripped := regexp.MustCompile(`\([^)]*\)`).ReplaceAllString(body, "")
	stripped = regexp.MustCompile(`node\s*(?:\[[^]]*\])?\s*\{[^}]*\}`).ReplaceAllString(stripped, "")
	stripped = strings.ReplaceAll(stripped, "--", "")
	if regexp.MustCompile(`[A-Za-z]+`).MatchString(stripped) {
		return true, "path contains an unrecognized TikZ operator"
	}
	if strings.Contains(body, "\\") {
		return true, "path contains a macro or unsupported command"
	}
	return false, ""
}

func topLevelOperator(body, op string) bool {
	depth := 0
	for i := 0; i+len(op) <= len(body); i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && body[i:i+len(op)] == op {
			return true
		}
	}
	return false
}

func coordinateExprs(body string) []string {
	re := regexp.MustCompile(`\(([^()]*)\)`)
	ms := re.FindAllStringSubmatch(body, -1)
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

func hasArrow(opts string, styles map[string]string) bool {
	if arrowSyntax(opts) {
		return true
	}
	return styleHasArrow(opts, styles, map[string]bool{})
}

func optionHasUnknownStyle(opts string, styles map[string]string) bool {
	known := map[string]bool{"draw": true, "fill": true, "thick": true, "very thick": true, "thin": true, "rectangle": true, "rounded corners": true}
	for _, raw := range strings.Split(opts, ",") {
		name := strings.TrimSpace(raw)
		if name == "" || strings.ContainsAny(name, "=-><{}[]") || known[name] {
			continue
		}
		if _, ok := styles[name]; !ok && regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`).MatchString(name) {
			return true
		}
	}
	return false
}

func styleHasArrow(opts string, styles map[string]string, seen map[string]bool) bool {
	for _, raw := range strings.Split(opts, ",") {
		name := strings.TrimSpace(raw)
		if def, ok := styles[name]; ok && !seen[name] {
			if arrowSyntax(def) {
				return true
			}
			seen[name] = true
			if styleHasArrow(def, styles, seen) {
				return true
			}
		}
	}
	return false
}

func arrowSyntax(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "->") || regexp.MustCompile(`-\s*\{?\s*[a-z][a-z0-9]*`).MatchString(lower)
}

func nonCollinear(a, b, c Point) bool {
	return math.Abs((b.x-a.x)*(c.y-b.y)-(b.y-a.y)*(c.x-b.x)) > 1e-9
}

func collinear(a, b, c Point) bool {
	return math.Abs((b.x-a.x)*(c.y-b.y)-(b.y-a.y)*(c.x-b.x)) <= 1e-9
}

func sameDirection(a, b, c Point) bool {
	return (b.x-a.x)*(c.x-b.x)+(b.y-a.y)*(c.y-b.y) > 1e-9
}

func sameIncomingDirection(prevA, tip, prevB Point) bool {
	ax, ay := tip.x-prevA.x, tip.y-prevA.y
	bx, by := tip.x-prevB.x, tip.y-prevB.y
	return math.Abs(ax*by-ay*bx) <= 1e-9 && ax*bx+ay*by > 1e-9
}

func sameCoordinateExpr(a, b string, p Point, nodes map[string]nodeInfo, coords map[string]Point, sx, sy float64) bool {
	if strings.TrimSpace(a) == strings.TrimSpace(b) {
		return true
	}
	q, ok := resolvePoint(a, nodes, coords, sx, sy)
	return ok && samePoint(q, p)
}

func graphJunctions(segments []segment, nodes map[string]nodeInfo) []Point {
	var points []Point
	for _, seg := range segments {
		for _, p := range []Point{seg.a, seg.b} {
			found := false
			for _, q := range points {
				if samePoint(p, q) {
					found = true
					break
				}
			}
			if !found {
				points = append(points, p)
			}
		}
	}
	var out []Point
	for _, p := range points {
		nodePoint := false
		for _, n := range nodes {
			if n.name != "" && pointRectDistance(p, n.rect) < 1e-6 {
				nodePoint = true
				break
			}
		}
		if nodePoint {
			continue
		}
		degree := 0
		for _, seg := range segments {
			if samePoint(seg.a, p) || samePoint(seg.b, p) {
				degree++
			}
		}
		if degree >= 3 {
			out = append(out, p)
		}
	}
	return out
}

func resolvePoint(expr string, nodes map[string]nodeInfo, coords map[string]Point, sx, sy float64) (Point, bool) {
	expr = strings.TrimSpace(expr)
	if strings.Contains(expr, "|-") {
		parts := strings.SplitN(expr, "|-", 2)
		a, okA := resolvePoint(parts[0], nodes, coords, sx, sy)
		b, okB := resolvePoint(parts[1], nodes, coords, sx, sy)
		return Point{x: a.x, y: b.y}, okA && okB
	}
	if strings.Contains(expr, ".") {
		parts := strings.SplitN(expr, ".", 2)
		if n, ok := nodes[parts[0]]; ok {
			p := n.p
			switch strings.TrimSpace(parts[1]) {
			case "north":
				p.y = n.rect.maxY
			case "south":
				p.y = n.rect.minY
			case "east":
				p.x = n.rect.maxX
			case "west":
				p.x = n.rect.minX
			case "north east":
				p.x, p.y = n.rect.maxX, n.rect.maxY
			case "north west":
				p.x, p.y = n.rect.minX, n.rect.maxY
			case "south east":
				p.x, p.y = n.rect.maxX, n.rect.minY
			case "south west":
				p.x, p.y = n.rect.minX, n.rect.minY
			default:
				return Point{}, false
			}
			return p, true
		}
	}
	if p, ok := coords[expr]; ok {
		return p, true
	}
	return numericPoint(expr, sx, sy)
}

func numericPoint(expr string, sx, sy float64) (Point, bool) {
	parts := strings.Split(expr, ",")
	if len(parts) != 2 {
		return Point{}, false
	}
	x, errX := parseCoordNumber(strings.TrimSpace(parts[0]), sx)
	y, errY := parseCoordNumber(strings.TrimSpace(parts[1]), sy)
	return Point{x, y}, errX == nil && errY == nil
}

func parseCoordNumber(s string, scale float64) (float64, error) {
	s = strings.TrimSpace(s)
	unit := ""
	if strings.HasSuffix(s, "cm") {
		unit, s = "cm", strings.TrimSpace(strings.TrimSuffix(s, "cm"))
	} else if strings.HasSuffix(s, "mm") {
		unit, s = "mm", strings.TrimSpace(strings.TrimSuffix(s, "mm"))
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	if unit == "mm" {
		return n, nil
	}
	if unit == "cm" {
		return n * 10, nil
	}
	return n * scale, nil
}

func attachedToNode(p Point, expr, name string, node nodeInfo) bool {
	trimmed := strings.TrimSpace(expr)
	if (trimmed == name || strings.HasPrefix(trimmed, name+".")) || pointRectDistance(p, node.rect) < 1e-6 {
		return true
	}
	return false
}

func pathNodeRefs(exprs []string, nodes map[string]nodeInfo) []string {
	var refs []string
	for _, expr := range exprs {
		trim := strings.TrimSpace(expr)
		if strings.Contains(trim, "|-") {
			refs = append(refs, pathNodeRefs(strings.Split(trim, "|-"), nodes)...)
			continue
		}
		name := strings.SplitN(trim, ".", 2)[0]
		if _, ok := nodes[name]; ok && !contains(refs, name) {
			refs = append(refs, name)
		}
	}
	return refs
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func distance(a, b Point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }
func samePoint(a, b Point) bool   { return distance(a, b) < 1e-6 }

func pointOnSegment(p, a, b Point) bool {
	if distance(a, p)+distance(p, b) > distance(a, b)+1e-6 {
		return false
	}
	return true
}

func nearestPointOnSegment(p, a, b Point) Point {
	dx, dy := b.x-a.x, b.y-a.y
	den := dx*dx + dy*dy
	if den == 0 {
		return a
	}
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / den
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return Point{a.x + t*dx, a.y + t*dy}
}

func pointRectDistance(p Point, r Rect) float64 {
	dx := math.Max(math.Max(r.minX-p.x, 0), p.x-r.maxX)
	dy := math.Max(math.Max(r.minY-p.y, 0), p.y-r.maxY)
	return math.Hypot(dx, dy)
}

func segmentRectDistance(a, b Point, r Rect) float64 {
	if pointInRect(a, r) || pointInRect(b, r) || segmentsIntersect(a, b, Point{r.minX, r.minY}, Point{r.maxX, r.minY}) || segmentsIntersect(a, b, Point{r.maxX, r.minY}, Point{r.maxX, r.maxY}) || segmentsIntersect(a, b, Point{r.maxX, r.maxY}, Point{r.minX, r.maxY}) || segmentsIntersect(a, b, Point{r.minX, r.maxY}, Point{r.minX, r.minY}) {
		return 0
	}
	best := math.Inf(1)
	for _, e := range [][2]Point{{{r.minX, r.minY}, {r.maxX, r.minY}}, {{r.maxX, r.minY}, {r.maxX, r.maxY}}, {{r.maxX, r.maxY}, {r.minX, r.maxY}}, {{r.minX, r.maxY}, {r.minX, r.minY}}} {
		best = math.Min(best, segmentSegmentDistance(a, b, e[0], e[1]))
	}
	return best
}

func pointInRect(p Point, r Rect) bool {
	return p.x >= r.minX && p.x <= r.maxX && p.y >= r.minY && p.y <= r.maxY
}

func segmentsIntersect(a, b, c, d Point) bool {
	cross := func(u, v Point) float64 { return u.x*v.y - u.y*v.x }
	v1, v2 := Point{b.x - a.x, b.y - a.y}, Point{c.x - a.x, c.y - a.y}
	w1, w2 := Point{d.x - c.x, d.y - c.y}, Point{a.x - c.x, a.y - c.y}
	v3 := Point{b.x - a.x, b.y - a.y}
	w3 := Point{d.x - c.x, d.y - c.y}
	c1, c2 := cross(v1, v2), cross(v3, Point{d.x - a.x, d.y - a.y})
	c3, c4 := cross(w1, w2), cross(w3, Point{b.x - c.x, b.y - c.y})
	if math.Abs(c1) < 1e-9 && pointOnSegment(c, a, b) || math.Abs(c2) < 1e-9 && pointOnSegment(d, a, b) || math.Abs(c3) < 1e-9 && pointOnSegment(a, c, d) || math.Abs(c4) < 1e-9 && pointOnSegment(b, c, d) {
		return true
	}
	return (c1 > 0) != (c2 > 0) && (c3 > 0) != (c4 > 0)
}

func segmentSegmentDistance(a, b, c, d Point) float64 {
	if segmentsIntersect(a, b, c, d) {
		return 0
	}
	return math.Min(math.Min(distance(nearestPointOnSegment(a, c, d), a), distance(nearestPointOnSegment(b, c, d), b)), math.Min(distance(nearestPointOnSegment(c, a, b), c), distance(nearestPointOnSegment(d, a, b), d)))
}

func lineNumber(src string, pos int) int { return 1 + strings.Count(src[:pos], "\n") }

func reviewIssue(path string, line int, category string, measure float64, text string) Issue {
	return Issue{Severity: SeverityReview, Category: category, Path: path, Line: line, MeasureMM: measure, Text: text}
}

func dedupeIssues(in []Issue) []Issue {
	seen := map[string]bool{}
	out := make([]Issue, 0, len(in))
	for _, issue := range in {
		key := fmt.Sprintf("%s|%s|%s|%d|%.6f|%s", issue.Severity, issue.Category, issue.Path, issue.Line, issue.MeasureMM, issue.Text)
		if !seen[key] {
			seen[key] = true
			out = append(out, issue)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Category < out[j].Category
	})
	return out
}

func scanTree(root string) ([]Issue, int, error) {
	var issues []Issue
	sources := 0
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".tex" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		result := scanSource(path, string(data))
		if result.Scanned {
			sources++
			issues = append(issues, result.Issues...)
		}
		return nil
	})
	return issues, sources, err
}

func marshalIssue(issue Issue) ([]byte, error) { return json.Marshal(issue) }

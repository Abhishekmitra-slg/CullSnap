// Package logo draws CullSnap's logo: a shutter of five blades, of which one, in
// the green of a picked photo, steps out of the ring. Every icon file of the app
// comes from this one drawing, through tools/logo. The app itself does not use it.
package logo

import (
	"fmt"
	"math"
	"strings"
)

// blades is the number of shutter blades. With five, the four white ones read as a "C".
const blades = 5

type point struct{ x, y float64 }

func (p point) add(q point) point     { return point{p.x + q.x, p.y + q.y} }
func (p point) scale(f float64) point { return point{p.x * f, p.y * f} }
func (p point) towards(q point) point {
	d := q.add(p.scale(-1))
	return d.scale(1 / math.Hypot(d.x, d.y))
}
func onCircle(radius, a float64) point { return point{radius * math.Cos(a), radius * math.Sin(a)} }
func (p point) angle() float64         { return math.Atan2(p.y, p.x) }
func lerp(p, q point, t float64) point { return p.scale(1 - t).add(q.scale(t)) }

// segment is a line to "to", or a cubic curve when "curve" is set.
type segment struct {
	curve  bool
	c1, c2 point
	to     point
}

// outline is a closed shape.
type outline struct {
	start    point
	segments []segment
}

func (o *outline) line(to point) { o.segments = append(o.segments, segment{to: to}) }

func (o *outline) cubic(c1, c2, to point) {
	o.segments = append(o.segments, segment{curve: true, c1: c1, c2: c2, to: to})
}

func (o *outline) last() point {
	if len(o.segments) == 0 {
		return o.start
	}
	return o.segments[len(o.segments)-1].to
}

// corner rounds off the corner at "at", ending at "to".
func (o *outline) corner(at, to point) {
	const pull = 0.6
	o.cubic(lerp(o.last(), at, pull), lerp(to, at, pull), to)
}

// placed returns the shape scaled and then moved.
func (o outline) placed(scale float64, move point) outline {
	put := func(p point) point { return p.scale(scale).add(move) }
	placed := outline{start: put(o.start), segments: make([]segment, len(o.segments))}
	for i, s := range o.segments {
		placed.segments[i] = segment{curve: s.curve, c1: put(s.c1), c2: put(s.c2), to: put(s.to)}
	}
	return placed
}

// svg writes the shape as the "d" of an SVG path.
func (o outline) svg() string {
	var d strings.Builder
	fmt.Fprintf(&d, "M%.2f %.2f", o.start.x, o.start.y)
	for _, s := range o.segments {
		if s.curve {
			fmt.Fprintf(&d, "C%.2f %.2f %.2f %.2f %.2f %.2f", s.c1.x, s.c1.y, s.c2.x, s.c2.y, s.to.x, s.to.y)
		} else {
			fmt.Fprintf(&d, "L%.2f %.2f", s.to.x, s.to.y)
		}
	}
	return d.String() + "Z"
}

// shape is how the mark is proportioned, in units of a tile that is 1 wide.
type shape struct {
	radius  float64 // of the ring of blades
	opening float64 // from the middle to the corners of the opening
	gap     float64 // between two blades
	step    float64 // how far the picked blade steps out
	corner  float64 // how much of each edge a rounded corner takes
}

var (
	// regular is the logo as it is meant to look.
	regular = shape{radius: 0.35, opening: 0.152, gap: 0.045, step: 0.056, corner: 0.018}
	// small is for icons of up to 32 pixels, where thin gaps would blur away.
	small = shape{radius: 0.395, opening: 0.165, gap: 0.075, step: 0.03, corner: 0.008}
	// tiny is for icons of up to 20 pixels, where a gap needs more than a whole pixel.
	tiny = shape{radius: 0.42, opening: 0.18, gap: 0.095, step: 0.02, corner: 0.005}
)

// mark is the drawing without its tile, centred on 0, 0.
type mark struct {
	rest   []outline // the white blades
	picked outline
}

// turn is where the first corner of the opening lies. It makes an edge of the
// lowest blade level, so that the mark stands on a flat base.
const turn = 54 * math.Pi / 180

func (s shape) mark() mark {
	const step = 2 * math.Pi / blades
	// Of all directions the blades point in, this is nearest to the upper right.
	const upperRight = -28 * math.Pi / 180

	var m mark
	nearest := math.Inf(1)
	var pickedAt int
	all := make([]outline, blades)
	directions := make([]float64, blades)
	for i := range all {
		all[i], directions[i] = s.blade(turn + float64(i)*step)
		away := math.Abs(math.Remainder(directions[i]-upperRight, 2*math.Pi))
		if away < nearest {
			nearest, pickedAt = away, i
		}
	}
	// The picked blade makes the mark heavier on its side. Half the step back
	// puts the middle of the whole where the eye expects it.
	out := onCircle(s.step, directions[pickedAt])
	back := out.scale(-0.5)
	for i, blade := range all {
		if i == pickedAt {
			m.picked = blade.placed(1, out.add(back))
			continue
		}
		m.rest = append(m.rest, blade.placed(1, back))
	}
	return m
}

// blade returns the blade whose inner corner is at the angle a, and the
// direction in which it lies. Each blade is bounded by two neighbouring edges
// of the opening, drawn on until they meet the ring.
func (s shape) blade(a float64) (blade outline, direction float64) {
	const step = 2 * math.Pi / blades
	before, at, after := onCircle(s.opening, a-step), onCircle(s.opening, a), onCircle(s.opening, a+step)

	// Both edges move into the blade by half the gap.
	along, alongBefore := at.towards(after), before.towards(at)
	edge := at.add(point{along.y, -along.x}.scale(s.gap / 2))
	edgeBefore := at.add(point{-alongBefore.y, alongBefore.x}.scale(s.gap / 2))

	inner := meet(edge, along, edgeBefore, alongBefore)
	end, endBefore := toCircle(edge, along, s.radius), toCircle(edgeBefore, alongBefore, s.radius)

	c := s.corner
	from, to := endBefore.angle(), end.angle()
	sweep := math.Remainder(to-from, 2*math.Pi)
	trim := math.Copysign(c/s.radius, sweep)

	blade.start = inner.add(alongBefore.scale(c))
	blade.line(endBefore.add(alongBefore.scale(-c)))
	blade.corner(endBefore, onCircle(s.radius, from+trim))
	blade.arc(s.radius, from+trim, sweep-2*trim)
	blade.corner(end, end.add(along.scale(-c)))
	blade.line(inner.add(along.scale(c)))
	blade.corner(inner, blade.start)
	return blade, from + sweep/2
}

// arc adds a part of a circle around 0, 0. One curve is exact enough for the
// third of a circle a blade takes at most.
func (o *outline) arc(radius, from, sweep float64) {
	pull := radius * 4 / 3 * math.Tan(sweep/4)
	start, end := onCircle(radius, from), onCircle(radius, from+sweep)
	o.cubic(
		start.add(onCircle(pull, from+math.Pi/2)),
		end.add(onCircle(pull, from+sweep-math.Pi/2)),
		end,
	)
}

// meet returns where two lines cross, each given by a point and a direction.
func meet(p, d, q, e point) point {
	t := ((q.x-p.x)*e.y - (q.y-p.y)*e.x) / (d.x*e.y - d.y*e.x)
	return p.add(d.scale(t))
}

// toCircle returns where a line that starts inside a circle around 0, 0 leaves it.
func toCircle(p, d point, radius float64) point {
	b := p.x*d.x + p.y*d.y
	return p.add(d.scale(-b + math.Sqrt(b*b-(p.x*p.x+p.y*p.y-radius*radius))))
}

// tile returns a square of the given size around 0, 0 with the smooth corners
// of Apple's icons. The numbers are those of the corner that macOS draws.
func tile(size float64) outline {
	const radius = 0.225 // of the size, as in Apple's template
	r, h := radius*size, size/2
	// Each corner as (distance from the corner along the edge it comes from,
	// distance along the edge it goes to), in radii.
	steps := [][3]point{
		{{1.08849, 0}, {0.86841, 0}, {0.63149, 0.07491}},
		{{0.37282, 0.16906}, {0.16906, 0.37282}, {0.07491, 0.63149}},
		{{0, 0.86841}, {0, 1.08849}, {0, 1.52866}},
	}
	o := outline{start: point{-h + 1.52866*r, -h}}
	for side := range 4 {
		// The top right corner, turned by a quarter for each side.
		at := func(p point) point {
			q := point{h - p.x*r, -h + p.y*r}
			for range side {
				q = point{-q.y, q.x}
			}
			return q
		}
		o.line(at(point{1.52866, 0}))
		for _, s := range steps {
			o.cubic(at(s[0]), at(s[1]), at(s[2]))
		}
	}
	return o
}

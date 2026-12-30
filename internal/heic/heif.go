package heic

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
)

// Phones store a HEIC photo as a grid of small HEVC images, usually 512 pixels wide.
// Many FFmpeg versions, including the one that CullSnap downloads, only return the
// first of these tiles. Two photos with the same corner then look identical. This
// file therefore reads the structure of the photo and collects the HEVC data of all
// tiles, so that FFmpeg only has to decode plain HEVC and put the tiles together.
//
// The format is defined in ISO/IEC 14496-12 (boxes) and 23008-12 (HEIF).

// Limits for untrusted files. Real photos stay far below all of them.
const (
	maxFileSize   = 256 << 20
	maxPixels     = 250_000_000 // the largest phone photos have 200 million
	maxTilePixels = 64_000_000  // the largest full-frame camera photos have 61 million
	// maxDecodedBytes allows maxPixels in the usual format, with 1.5 bytes per pixel, and
	// 102 million pixels of a medium-format camera with 4 bytes per pixel. The tiles
	// together are larger than the photo.
	maxDecodedBytes = 500_000_000
	maxTiles        = 4096
	maxEntries      = 1 << 18 // of all lists in the file together
	maxProperties   = 255     // of one item
	// maxOverhead is what a stream may have beyond the content of the file: the
	// decoder settings, which each tile repeats, and the markers between the parts.
	maxOverhead = 4 << 20
)

// errNotHEIF means that the file has another format, whatever its name says. Some
// phones and tools save a JPEG as .heic.
var errNotHEIF = errors.New("not a HEIF file")

var errTruncated = errors.New("damaged HEIF file")

// photo describes how to build the main photo of a file from its tiles. A photo
// without a grid has one tile.
type photo struct {
	columns, rows int
	width, height int      // as a viewer shows it, after all filters
	filters       []string // FFmpeg filters that crop and turn the joined tiles
	tilePixels    int      // the most that the decoder may allocate for one tile
	stream        []byte   // all tiles as one HEVC byte stream, row by row; nil for other codecs
}

// readPhoto reads the main photo of a HEIF file.
func readPhoto(path string) (*photo, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return parsePhoto(data)
}

// readFile reads a whole HEIF file of a reasonable size.
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only

	if !hasHEIFHeader(f) {
		return nil, errNotHEIF
	}
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to inspect: %w", err)
	}
	if info.Size() > maxFileSize {
		return nil, fmt.Errorf("file is too large: %d bytes", info.Size())
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(io.NewSectionReader(f, 0, info.Size()), data); err != nil {
		return nil, fmt.Errorf("failed to read: %w", err)
	}
	return data, nil
}

// Metadata returns the size of the main photo of a HEIF file as a viewer shows it, and
// its Exif data as a TIFF structure, which is nil if it has none.
func Metadata(path string) (width, height int, tiff []byte, err error) {
	data, err := readFile(path)
	if err != nil {
		return 0, 0, nil, err
	}
	c, err := parseContainer(data)
	if err != nil {
		return 0, 0, nil, err
	}
	p, _, err := c.geometry()
	if err != nil {
		return 0, 0, nil, err
	}
	return p.width, p.height, c.exif(), nil
}

// maxExifItems is how many Exif items are tried. A photo has one, and each try can copy
// as much as the file holds, so a crafted file with thousands would use gigabytes.
const maxExifItems = 4

// exif returns the TIFF structure of an Exif item, or nil. The one that describes the
// main photo comes first.
func (c *container) exif() []byte {
	var items []uint32
	for item, kind := range c.types {
		if kind == "Exif" {
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(a, b uint32) int {
		if first, second := slices.Contains(c.describes[a], c.primary), slices.Contains(c.describes[b], c.primary); first != second {
			if first {
				return -1
			}
			return 1
		}
		return cmp.Compare(a, b)
	})
	for _, item := range items[:min(len(items), maxExifItems)] {
		data, err := c.data(item)
		if err != nil || len(data) < 4 {
			continue
		}
		// The item starts with the number of bytes to skip before the TIFF structure.
		if skip := uint64(binary.BigEndian.Uint32(data)); skip <= uint64(len(data)-4) {
			return data[4+skip:]
		}
	}
	return nil
}

func hasHEIFHeader(f io.ReaderAt) bool {
	header := make([]byte, 8)
	_, err := f.ReadAt(header, 0)
	return err == nil && string(header[4:]) == "ftyp"
}

func parsePhoto(data []byte) (*photo, error) {
	c, err := parseContainer(data)
	if err != nil {
		return nil, err
	}
	p, tiles, err := c.geometry()
	if err != nil {
		return nil, err
	}
	itemType := c.types[c.primary]
	if p.tilePixels > maxTilePixels {
		return nil, fmt.Errorf("unsupported tile size: %d pixels", p.tilePixels)
	}
	if itemType != "hvc1" && itemType != "grid" {
		return p, nil
	}

	for _, tile := range tiles {
		if p.stream, err = c.appendHEVC(p.stream, tile); err != nil {
			return nil, fmt.Errorf("failed to read tile %d: %w", tile, err)
		}
		if err := checkDecodedSize(p.tilePixels*len(tiles), c.halfBytes); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// geometry reads the size and turning of the main photo, and lists its tiles.
func (c *container) geometry() (*photo, []uint32, error) {
	var err error
	p := &photo{columns: 1, rows: 1}
	tiles := []uint32{c.primary}
	itemType := c.types[c.primary]
	switch itemType {
	case "hvc1", "av01", "avc1", "jpeg":
		p.width, p.height, err = c.size(c.primary)
		p.tilePixels = decodedPixels(p.width, p.height)
	case "grid":
		tiles = c.tiles[c.primary]
		err = c.readGrid(p, tiles)
	default:
		return nil, nil, fmt.Errorf("unsupported photo type %q", itemType)
	}
	if err != nil {
		return nil, nil, err
	}
	if p.width <= 0 || p.height <= 0 || p.width > maxPixels/p.height {
		return nil, nil, fmt.Errorf("unsupported photo size %dx%d", p.width, p.height)
	}
	// The last tiles can reach beyond the photo.
	p.crop(0, 0, p.width, p.height)
	if err := c.addTransforms(p); err != nil {
		return nil, nil, err
	}
	return p, tiles, nil
}

func checkDecodedSize(pixels, halfBytes int) error {
	if size := pixels * halfBytes / 2; size > maxDecodedBytes {
		return fmt.Errorf("photo is too large: %d bytes when decoded", size)
	}
	return nil
}

// decodedPixels returns the most pixels that a picture of this size has while it is
// decoded. Decoders pad both sides to a multiple of at most 128.
func decodedPixels(width, height int) int {
	return (width + 127) / 128 * 128 * ((height + 127) / 128 * 128)
}

func (p *photo) crop(left, top, width, height int) {
	p.width, p.height = width, height
	p.filters = append(p.filters, fmt.Sprintf("crop=%d:%d:%d:%d:exact=1", width, height, left, top))
}

// property is one entry of the shared property list, such as a size or a rotation.
type property struct {
	kind string
	body []byte
}

// extent is a piece of an item's data. Offsets are relative to the file or, if
// inside is set, to the data box in the metadata.
type extent struct {
	offset, length uint64
	inside         bool
}

// container holds the metadata of a HEIF file. An item is a photo, tile or thumbnail.
type container struct {
	file       []byte
	inside     []byte // the idat box
	entries    int    // read so far, see maxEntries
	halfBytes  int    // see pixelHalfBytes; the highest of all tiles read so far
	primary    uint32
	types      map[uint32]string
	extents    map[uint32][]extent
	tiles      map[uint32][]uint32
	describes  map[uint32][]uint32 // the items that an item says something about
	properties []property
	assigned   map[uint32][]int // indexes into properties, in the order to apply them
}

func parseContainer(data []byte) (*container, error) {
	c := &container{
		file:      data,
		types:     make(map[uint32]string),
		extents:   make(map[uint32][]extent),
		tiles:     make(map[uint32][]uint32),
		describes: make(map[uint32][]uint32),
		assigned:  make(map[uint32][]int),
	}
	meta, err := findBox(data, "meta")
	if err != nil {
		return nil, err
	}
	if len(meta) < 4 {
		return nil, errTruncated
	}
	parsers := map[string]func(*reader){
		"pitm": c.parsePrimary,
		"iinf": c.parseTypes,
		"iloc": c.parseLocations,
		"iref": c.parseReferences,
		"iprp": c.parseProperties,
		"idat": func(r *reader) { c.inside = r.rest() },
	}
	err = eachBox(meta[4:], func(kind string, body []byte) error {
		parse := parsers[kind]
		if parse == nil {
			return nil
		}
		r := &reader{data: body}
		if parse(r); r.failed {
			return fmt.Errorf("%w: %s", errTruncated, kind)
		}
		return nil
	})
	return c, err
}

// addEntry counts an entry of any list. It returns false if there are too many, since
// an entry can use far more memory than space in the file.
func (c *container) addEntry() bool {
	c.entries++
	return c.entries <= maxEntries
}

func (c *container) parsePrimary(r *reader) {
	version, _ := r.versionAndFlags()
	c.primary = r.id(version > 0)
}

func (c *container) parseTypes(r *reader) {
	if version, _ := r.versionAndFlags(); version == 0 {
		r.uint(2)
	} else {
		r.uint(4)
	}
	err := eachBox(r.rest(), func(kind string, body []byte) error {
		entry := &reader{data: body}
		version, _ := entry.versionAndFlags()
		if kind != "infe" || version < 2 {
			return nil // older entries cannot describe photos
		}
		id := entry.id(version > 2)
		entry.uint(2) // protection
		itemType := string(entry.take(4))
		if entry.failed || !c.addEntry() {
			return errTruncated
		}
		c.types[id] = itemType
		return nil
	})
	r.failed = r.failed || err != nil
}

func (c *container) parseLocations(r *reader) {
	version, _ := r.versionAndFlags()
	sizes := r.uint(1)
	offsetSize, lengthSize := int(sizes>>4), int(sizes&15)
	sizes = r.uint(1)
	baseSize, indexSize := int(sizes>>4), int(sizes&15)
	if version == 0 {
		indexSize = 0
	}
	wide := version >= 2
	for count := r.id(wide); count > 0 && !r.failed; count-- {
		id := r.id(wide)
		method := uint64(0)
		if version > 0 {
			method = r.uint(2) & 15
		}
		r.uint(2) // another file, which photos do not use
		base := r.uint(baseSize)
		for n := r.uint(2); n > 0 && !r.failed; n-- {
			r.uint(indexSize)
			offset, length := r.uint(offsetSize), r.uint(lengthSize)
			if method > 1 || offset > uint64(maxFileSize) || base > uint64(maxFileSize) {
				r.failed = true
				return
			}
			// An extent can take no space in the file, so its size does not limit them.
			if !c.addEntry() {
				r.failed = true
				return
			}
			c.extents[id] = append(c.extents[id], extent{offset: base + offset, length: length, inside: method == 1})
		}
	}
}

func (c *container) parseReferences(r *reader) {
	version, _ := r.versionAndFlags()
	wide := version > 0
	err := eachBox(r.rest(), func(kind string, body []byte) error {
		into := c.tiles     // "derived from these images"
		if kind == "cdsc" { // "describes these items"
			into = c.describes
		} else if kind != "dimg" {
			return nil
		}
		ref := &reader{data: body}
		from := ref.id(wide)
		for n := ref.uint(2); n > 0 && !ref.failed; n-- {
			if !c.addEntry() {
				return errTruncated
			}
			into[from] = append(into[from], ref.id(wide))
		}
		if ref.failed {
			return errTruncated
		}
		return nil
	})
	r.failed = r.failed || err != nil
}

func (c *container) parseProperties(r *reader) {
	err := eachBox(r.rest(), func(kind string, body []byte) error {
		switch kind {
		case "ipco":
			return eachBox(body, func(kind string, body []byte) error {
				if !c.addEntry() {
					return errTruncated
				}
				c.properties = append(c.properties, property{kind: kind, body: body})
				return nil
			})
		case "ipma":
			assoc := &reader{data: body}
			version, flags := assoc.versionAndFlags()
			for n := assoc.uint(4); n > 0 && !assoc.failed; n-- {
				id := assoc.id(version > 0)
				for m := assoc.uint(1); m > 0 && !assoc.failed; m-- {
					// The top bit says whether a reader must know the property.
					index := assoc.uint(1) & 0x7f
					if flags&1 != 0 {
						index = index<<8 | assoc.uint(1)
					}
					if len(c.assigned[id]) >= maxProperties || !c.addEntry() {
						return errTruncated
					}
					if index > 0 { // 0 means "none"
						c.assigned[id] = append(c.assigned[id], int(index)-1) //nolint:gosec // at most 15 bits
					}
				}
			}
			if assoc.failed {
				return errTruncated
			}
		}
		return nil
	})
	r.failed = r.failed || err != nil
}

// find returns the first property of the given kind that belongs to an item.
func (c *container) find(item uint32, kind string) (*reader, error) {
	for _, index := range c.assigned[item] {
		if index < len(c.properties) && c.properties[index].kind == kind {
			return &reader{data: c.properties[index].body}, nil
		}
	}
	return nil, fmt.Errorf("%w: item %d has no %s", errTruncated, item, kind)
}

func (c *container) size(item uint32) (width, height int, err error) {
	r, err := c.find(item, "ispe")
	if err != nil {
		return 0, 0, err
	}
	r.versionAndFlags()
	width, height = r.dimension(4), r.dimension(4)
	if r.failed {
		return 0, 0, errTruncated
	}
	return width, height, nil
}

// addTransforms adds the rotation, flip and crop that a viewer has to apply. Their
// order matters. The format allows each only once, and FFmpeg needs memory for a whole
// picture per filter.
func (c *container) addTransforms(p *photo) error {
	seen := make(map[string]bool)
	for _, index := range c.assigned[c.primary] {
		if index >= len(c.properties) {
			return errTruncated
		}
		kind := c.properties[index].kind
		if kind == "irot" || kind == "imir" || kind == "clap" {
			if seen[kind] {
				return fmt.Errorf("%w: more than one %s", errTruncated, kind)
			}
			seen[kind] = true
		}
		r := &reader{data: c.properties[index].body}
		switch kind {
		case "irot":
			switch r.uint(1) & 3 { // quarter turns to the left
			case 1:
				p.filters = append(p.filters, "transpose=2")
				p.width, p.height = p.height, p.width
			case 2:
				p.filters = append(p.filters, "hflip", "vflip")
			case 3:
				p.filters = append(p.filters, "transpose=1")
				p.width, p.height = p.height, p.width
			}
		case "imir":
			if r.uint(1)&1 == 0 {
				p.filters = append(p.filters, "vflip")
			} else {
				p.filters = append(p.filters, "hflip")
			}
		case "clap":
			width, height := r.fraction(), r.fraction()
			// The offsets are between the centers of the crop and of the photo.
			left := (float64(p.width)-width)/2 + r.fraction()
			top := (float64(p.height)-height)/2 + r.fraction()
			w, h := int(math.Round(width)), int(math.Round(height))
			x, y := int(math.Round(left)), int(math.Round(top))
			if r.failed || w < 1 || h < 1 || x < 0 || y < 0 || w > p.width-x || h > p.height-y {
				return fmt.Errorf("%w: crop outside the photo", errTruncated)
			}
			p.crop(x, y, w, h)
		}
		if r.failed {
			return errTruncated
		}
	}
	return nil
}

func (c *container) readGrid(p *photo, tiles []uint32) error {
	data, err := c.data(c.primary)
	if err != nil {
		return err
	}
	r := &reader{data: data}
	r.uint(1) // version
	sizeBytes := 2
	if r.uint(1)&1 != 0 {
		sizeBytes = 4
	}
	p.rows, p.columns = int(r.uint(1))+1, int(r.uint(1))+1 //nolint:gosec // one byte each
	p.width, p.height = r.dimension(sizeBytes), r.dimension(sizeBytes)
	if r.failed {
		return errTruncated
	}
	if len(tiles) != p.rows*p.columns || len(tiles) > maxTiles {
		return fmt.Errorf("unsupported grid: %d tiles for %dx%d", len(tiles), p.columns, p.rows)
	}

	var tileWidth, tileHeight int
	for i, tile := range tiles {
		if kind := c.types[tile]; kind != "hvc1" {
			return fmt.Errorf("unsupported tile type %q", kind)
		}
		width, height, err := c.size(tile)
		if err != nil {
			return err
		}
		if i == 0 {
			tileWidth, tileHeight = width, height
		}
		if width != tileWidth || height != tileHeight {
			return errors.New("unsupported grid: tiles differ in size")
		}
	}
	if tileWidth == 0 || tileHeight == 0 || tileWidth > maxPixels/tileHeight ||
		tileWidth*tileHeight > maxPixels/len(tiles) ||
		tileWidth*p.columns < p.width || tileHeight*p.rows < p.height {
		return fmt.Errorf("unsupported grid: %dx%d tiles of %dx%d for a photo of %dx%d",
			p.columns, p.rows, tileWidth, tileHeight, p.width, p.height)
	}
	p.tilePixels = decodedPixels(tileWidth, tileHeight)
	return nil
}

// data returns the content of an item.
func (c *container) data(item uint32) ([]byte, error) {
	extents := c.extents[item]
	if len(extents) == 0 {
		return nil, fmt.Errorf("%w: item %d has no data", errTruncated, item)
	}
	var content []byte
	for _, e := range extents {
		source := c.file
		if e.inside {
			source = c.inside
		}
		if e.offset > uint64(len(source)) {
			return nil, errTruncated
		}
		source = source[e.offset:]
		if e.length == 0 { // everything that is left
			e.length = uint64(len(source))
		}
		if e.length > uint64(len(source)) {
			return nil, errTruncated
		}
		if len(extents) == 1 {
			return source[:e.length], nil
		}
		if len(content) > len(c.file) {
			return nil, errTruncated // overlapping pieces
		}
		content = append(content, source[:e.length]...)
	}
	return content, nil
}

var (
	startCode = []byte{0, 0, 0, 1}
	// endOfSequence makes the decoder treat the next tile as the start of a new video,
	// so that no tile depends on or replaces another one.
	endOfSequence = []byte{0, 0, 0, 1, 36 << 1, 1}
)

// appendHEVC adds a tile to a HEVC byte stream: first the decoder settings, which HEIF
// stores separately, then the image itself.
func (c *container) appendHEVC(stream []byte, item uint32) ([]byte, error) {
	config, err := c.find(item, "hvcC")
	if err != nil {
		return nil, err
	}
	config.take(21)
	lengthSize := int(config.uint(1)&3) + 1 //nolint:gosec // two bits
	for arrays := config.uint(1); arrays > 0 && !config.failed; arrays-- {
		config.uint(1) // kind of setting
		for n := config.uint(2); n > 0 && !config.failed; n-- {
			unit := config.take(config.uint(2))
			if unitType(unit) == unitSPS {
				halfBytes, err := pixelHalfBytes(unit)
				if err != nil {
					return nil, err
				}
				c.halfBytes = max(c.halfBytes, halfBytes)
			}
			if stream, err = c.appendUnit(stream, unit); err != nil {
				return nil, err
			}
		}
	}
	if config.failed || c.halfBytes == 0 {
		return nil, errTruncated
	}

	data, err := c.data(item)
	if err != nil {
		return nil, err
	}
	for r := (&reader{data: data}); len(r.data) > 0; {
		unit := r.take(r.uint(lengthSize))
		// The format was taken from the settings above, so the image must not replace them.
		if r.failed || unitType(unit) == unitSPS {
			return nil, errTruncated
		}
		if stream, err = c.appendUnit(stream, unit); err != nil {
			return nil, err
		}
	}
	return append(stream, endOfSequence...), nil
}

func (c *container) appendUnit(stream, unit []byte) ([]byte, error) {
	// Tiles only share data in files made to exhaust memory.
	if len(stream)+len(unit) > len(c.file)+maxOverhead {
		return nil, errors.New("tiles are larger than the file")
	}
	// HEVC data never contains this. The decoder would see another unit here, which
	// would get around the checks of the picture format.
	if bytes.Contains(unit, []byte{0, 0, 1}) {
		return nil, errors.New("invalid HEVC data")
	}
	return append(append(stream, startCode...), unit...), nil
}

// findBox returns the content of the first box of the given kind.
func findBox(data []byte, wanted string) ([]byte, error) {
	var found []byte
	errFound := errors.New("found")
	err := eachBox(data, func(kind string, body []byte) error {
		if kind == wanted {
			found = body
			return errFound
		}
		return nil
	})
	if errors.Is(err, errFound) {
		return found, nil
	}
	if err == nil {
		err = errTruncated
	}
	return nil, fmt.Errorf("no %s box: %w", wanted, err)
}

// eachBox calls visit for every box in data and stops at the first error.
func eachBox(data []byte, visit func(kind string, body []byte) error) error {
	for len(data) > 0 {
		r := &reader{data: data}
		size := r.uint(4)
		kind := string(r.take(4))
		header := uint64(8)
		switch size {
		case 0: // up to the end
			size = uint64(len(data))
		case 1:
			size = r.uint(8)
			header = 16
		}
		if r.failed || size < header || size > uint64(len(data)) {
			return errTruncated
		}
		if err := visit(kind, data[header:size]); err != nil {
			return err
		}
		data = data[size:]
	}
	return nil
}

// reader reads big-endian values. After a read past the end, failed is set and every
// value is zero, so that callers can check once at the end.
type reader struct {
	data   []byte
	failed bool
}

func (r *reader) take(n uint64) []byte {
	if r.failed || n > uint64(len(r.data)) {
		r.failed = true
		return nil
	}
	taken := r.data[:n]
	r.data = r.data[n:]
	return taken
}

func (r *reader) rest() []byte {
	return r.take(uint64(len(r.data)))
}

// uint reads a number of up to 8 bytes.
func (r *reader) uint(size int) uint64 {
	var padded [8]byte
	if size < 0 || size > len(padded) {
		r.failed = true
		return 0
	}
	copy(padded[len(padded)-size:], r.take(uint64(size)))
	return binary.BigEndian.Uint64(padded[:])
}

// id reads an item number, which has 4 bytes in newer versions of a box and 2 in others.
func (r *reader) id(wide bool) uint32 {
	if wide {
		return uint32(r.uint(4)) //nolint:gosec // 4 bytes
	}
	return uint32(r.uint(2)) //nolint:gosec // 2 bytes
}

func (r *reader) dimension(size int) int {
	value := r.uint(size)
	if value > maxPixels {
		r.failed = true
		return 0
	}
	return int(value) //nolint:gosec // checked above
}

// fraction reads a signed numerator and a denominator of 4 bytes each.
func (r *reader) fraction() float64 {
	numerator, denominator := int32(uint32(r.uint(4))), r.uint(4) //nolint:gosec // the sign bit is meant to stay
	if denominator == 0 {
		r.failed = true
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func (r *reader) versionAndFlags() (version, flags uint64) {
	return r.uint(1), r.uint(3)
}

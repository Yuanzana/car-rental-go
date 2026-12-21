package contract

import (
	"encoding/binary"
	"errors"
	"sort"
)

// 本文件实现一个足够生成合同 PDF 的纯 Go TrueType 解析与子集化工具：
// 读取 cmap/hmtx/loca/glyf，按实际用到的字符重排字形编号并重建一份最小 TTF。
// 不依赖任何第三方 PDF/字体库，字形编号即 PDF 中的 CID（CIDToGIDMap /Identity）。

type ttfTableRef struct {
	offset uint32
	length uint32
}

type cmap4Segment struct {
	start          uint16
	end            uint16
	delta          uint16
	rangeOffset    uint16
	rangeOffsetPos int
}

type cmap12Group struct {
	startChar uint32
	endChar   uint32
	startGID  uint32
}

type ttfFont struct {
	data      []byte
	tables    map[string]ttfTableRef
	glyf      []byte
	hmtx      []byte
	unitsPer  uint16
	numGlyph  int
	numHmtx   int
	locFmt    int16
	ascender  int16
	descender int16
	bbox      [4]int16
	loca      []uint32

	cmapFormat int // 0 / 4 / 12
	cmap4      []cmap4Segment
	cmap12     []cmap12Group
}

func parseTTF(data []byte) (*ttfFont, error) {
	if len(data) < 12 {
		return nil, errors.New("ttf: file too short")
	}
	version := binary.BigEndian.Uint32(data[0:4])
	if version != 0x00010000 && version != 0x74727565 { // 1.0 or 'true'
		return nil, errors.New("ttf: unsupported sfnt version")
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	if len(data) < 12+numTables*16 {
		return nil, errors.New("ttf: truncated table directory")
	}
	tables := make(map[string]ttfTableRef, numTables)
	for i := 0; i < numTables; i++ {
		rec := 12 + i*16
		tag := string(data[rec : rec+4])
		offset := binary.BigEndian.Uint32(data[rec+8 : rec+12])
		length := binary.BigEndian.Uint32(data[rec+12 : rec+16])
		if uint64(offset)+uint64(length) > uint64(len(data)) {
			return nil, errors.New("ttf: table out of range")
		}
		tables[tag] = ttfTableRef{offset: offset, length: length}
	}
	need := func(tag string) ([]byte, error) {
		ref, ok := tables[tag]
		if !ok {
			return nil, errors.New("ttf: missing table " + tag)
		}
		return data[ref.offset : ref.offset+ref.length], nil
	}
	head, err := need("head")
	if err != nil || len(head) < 54 {
		return nil, errors.New("ttf: invalid head")
	}
	hhea, err := need("hhea")
	if err != nil || len(hhea) < 36 {
		return nil, errors.New("ttf: invalid hhea")
	}
	maxp, err := need("maxp")
	if err != nil || len(maxp) < 6 {
		return nil, errors.New("ttf: invalid maxp")
	}
	hmtx, err := need("hmtx")
	if err != nil {
		return nil, err
	}
	locaData, err := need("loca")
	if err != nil {
		return nil, err
	}
	glyf, err := need("glyf")
	if err != nil {
		return nil, err
	}
	cmapData, err := need("cmap")
	if err != nil {
		return nil, err
	}

	f := &ttfFont{
		data:      data,
		tables:    tables,
		glyf:      glyf,
		hmtx:      hmtx,
		unitsPer:  binary.BigEndian.Uint16(head[18:20]),
		locFmt:    int16(binary.BigEndian.Uint16(head[50:52])),
		numGlyph:  int(binary.BigEndian.Uint16(maxp[4:6])),
		numHmtx:   int(binary.BigEndian.Uint16(hhea[34:36])),
		ascender:  int16(binary.BigEndian.Uint16(hhea[4:6])),
		descender: int16(binary.BigEndian.Uint16(hhea[6:8])),
		bbox: [4]int16{
			int16(binary.BigEndian.Uint16(head[36:38])),
			int16(binary.BigEndian.Uint16(head[38:40])),
			int16(binary.BigEndian.Uint16(head[40:42])),
			int16(binary.BigEndian.Uint16(head[42:44])),
		},
	}
	if f.unitsPer == 0 {
		return nil, errors.New("ttf: zero unitsPerEm")
	}
	if f.numGlyph <= 0 || f.numHmtx <= 0 {
		return nil, errors.New("ttf: invalid glyph metrics")
	}
	if err := f.parseLoca(locaData); err != nil {
		return nil, err
	}
	if err := f.parseCmap(cmapData); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *ttfFont) parseLoca(data []byte) error {
	count := f.numGlyph + 1
	f.loca = make([]uint32, count)
	if f.locFmt == 0 {
		if len(data) < count*2 {
			return errors.New("ttf: truncated short loca")
		}
		for i := 0; i < count; i++ {
			f.loca[i] = uint32(binary.BigEndian.Uint16(data[i*2:i*2+2])) * 2
		}
	} else {
		if len(data) < count*4 {
			return errors.New("ttf: truncated long loca")
		}
		for i := 0; i < count; i++ {
			f.loca[i] = binary.BigEndian.Uint32(data[i*4 : i*4+4])
		}
	}
	return nil
}

func (f *ttfFont) parseCmap(data []byte) error {
	if len(data) < 4 {
		return errors.New("ttf: invalid cmap")
	}
	num := int(binary.BigEndian.Uint16(data[2:4]))
	if len(data) < 4+num*8 {
		return errors.New("ttf: truncated cmap")
	}
	type cand struct {
		format int
		offset int
		score  int
	}
	best := cand{score: -1}
	for i := 0; i < num; i++ {
		rec := 4 + i*8
		platform := binary.BigEndian.Uint16(data[rec : rec+2])
		encoding := binary.BigEndian.Uint16(data[rec+2 : rec+4])
		off := int(binary.BigEndian.Uint32(data[rec+4 : rec+8]))
		if off+2 > len(data) {
			continue
		}
		format := int(binary.BigEndian.Uint16(data[off : off+2]))
		score := -1
		switch format {
		case 12:
			if platform == 3 && encoding == 10 {
				score = 40
			} else if platform == 0 && (encoding == 4 || encoding == 6) {
				score = 35
			}
		case 4:
			if platform == 3 && encoding == 1 {
				score = 30
			} else if platform == 0 {
				score = 25
			}
		}
		if score > best.score {
			best = cand{format: format, offset: off, score: score}
		}
	}
	if best.score < 0 {
		return errors.New("ttf: no usable cmap")
	}
	f.cmapFormat = best.format
	if best.format == 4 {
		return f.parseCmap4(data[best.offset:], int(f.tables["cmap"].offset)+best.offset)
	}
	if err := f.parseCmap12(data[best.offset:]); err != nil {
		return err
	}
	return nil
}

func (f *ttfFont) parseCmap4(data []byte, subtableStart int) error {
	if len(data) < 14 {
		return errors.New("ttf: truncated cmap4")
	}
	segCount := int(binary.BigEndian.Uint16(data[6:8])) / 2
	if segCount <= 0 || len(data) < 16+8*segCount {
		return errors.New("ttf: invalid cmap4 segments")
	}
	endCodes := 14
	startCodes := endCodes + segCount*2 + 2
	deltas := startCodes + segCount*2
	rangeOffsets := deltas + segCount*2
	f.cmap4 = make([]cmap4Segment, 0, segCount)
	for i := 0; i < segCount; i++ {
		start := binary.BigEndian.Uint16(data[startCodes+i*2 : startCodes+i*2+2])
		end := binary.BigEndian.Uint16(data[endCodes+i*2 : endCodes+i*2+2])
		delta := binary.BigEndian.Uint16(data[deltas+i*2 : deltas+i*2+2])
		roPos := rangeOffsets + i*2
		ro := binary.BigEndian.Uint16(data[roPos : roPos+2])
		f.cmap4 = append(f.cmap4, cmap4Segment{
			start: start, end: end, delta: delta, rangeOffset: ro,
			rangeOffsetPos: subtableStart + roPos,
		})
	}
	return nil
}

func (f *ttfFont) parseCmap12(data []byte) error {
	if len(data) < 16 {
		return errors.New("ttf: truncated cmap12")
	}
	numGroups := int(binary.BigEndian.Uint32(data[12:16]))
	if len(data) < 16+numGroups*12 {
		return errors.New("ttf: truncated cmap12 groups")
	}
	f.cmap12 = make([]cmap12Group, 0, numGroups)
	for i := 0; i < numGroups; i++ {
		off := 16 + i*12
		f.cmap12 = append(f.cmap12, cmap12Group{
			startChar: binary.BigEndian.Uint32(data[off : off+4]),
			endChar:   binary.BigEndian.Uint32(data[off+4 : off+8]),
			startGID:  binary.BigEndian.Uint32(data[off+8 : off+12]),
		})
	}
	return nil
}

// glyphIndex 查询 Unicode 字符对应的字形编号；未收录返回 0。
func (f *ttfFont) glyphIndex(r rune) uint16 {
	c := uint32(r)
	switch f.cmapFormat {
	case 4:
		if c > 0xFFFF {
			return 0
		}
		ch := uint16(c)
		for _, seg := range f.cmap4 {
			if ch < seg.start {
				return 0
			}
			if ch <= seg.end {
				if seg.rangeOffset == 0 {
					return uint16(int(ch) + int(seg.delta))
				}
				pos := seg.rangeOffsetPos + int(seg.rangeOffset) + 2*int(ch-seg.start)
				if pos+2 > len(f.data) {
					return 0
				}
				g := binary.BigEndian.Uint16(f.data[pos : pos+2])
				if g == 0 {
					return 0
				}
				return uint16(int(g) + int(seg.delta))
			}
		}
		return 0
	case 12:
		idx := sort.Search(len(f.cmap12), func(i int) bool { return f.cmap12[i].endChar >= c })
		if idx >= len(f.cmap12) || c < f.cmap12[idx].startChar {
			return 0
		}
		g := f.cmap12[idx].startGID + (c - f.cmap12[idx].startChar)
		if g > 0xFFFF {
			return 0
		}
		return uint16(g)
	default:
		return 0
	}
}

func (f *ttfFont) glyphData(gid uint16) []byte {
	idx := int(gid)
	if idx < 0 || idx+1 >= len(f.loca) {
		return nil
	}
	start, end := f.loca[idx], f.loca[idx+1]
	if start >= end || int(end) > len(f.glyf) {
		return nil
	}
	return f.glyf[start:end]
}

func (f *ttfFont) advance(gid uint16) uint16 {
	idx := int(gid)
	if idx < 0 || idx >= f.numGlyph {
		return 0
	}
	if idx >= f.numHmtx {
		idx = f.numHmtx - 1
	}
	if idx*4+2 > len(f.hmtx) {
		return 0
	}
	return binary.BigEndian.Uint16(f.hmtx[idx*4 : idx*4+2])
}

func (f *ttfFont) lsb(gid uint16) int16 {
	idx := int(gid)
	if idx < 0 || idx >= f.numGlyph {
		return 0
	}
	if idx < f.numHmtx {
		if idx*4+4 > len(f.hmtx) {
			return 0
		}
		return int16(binary.BigEndian.Uint16(f.hmtx[idx*4+2 : idx*4+4]))
	}
	off := f.numHmtx*4 + (idx-f.numHmtx)*2
	if off+2 > len(f.hmtx) {
		return 0
	}
	return int16(binary.BigEndian.Uint16(f.hmtx[off : off+2]))
}

func (f *ttfFont) width1000(gid uint16) int {
	return int((uint32(f.advance(gid))*1000 + uint32(f.unitsPer)/2) / uint32(f.unitsPer))
}

func compositeComponents(glyph []byte) []uint16 {
	if len(glyph) < 10 {
		return nil
	}
	if int16(binary.BigEndian.Uint16(glyph[0:2])) >= 0 {
		return nil
	}
	var out []uint16
	p := 10
	for p+4 <= len(glyph) {
		flags := binary.BigEndian.Uint16(glyph[p : p+2])
		comp := binary.BigEndian.Uint16(glyph[p+2 : p+4])
		out = append(out, comp)
		p += 4
		if flags&0x0001 != 0 { // ARG_1_AND_2_ARE_WORDS
			p += 4
		} else {
			p += 2
		}
		if flags&0x0008 != 0 { // WE_HAVE_A_SCALE
			p += 2
		} else if flags&0x0040 != 0 { // WE_HAVE_AN_X_AND_Y_SCALE
			p += 4
		} else if flags&0x0080 != 0 { // WE_HAVE_A_TWO_BY_TWO
			p += 8
		}
		if flags&0x0020 == 0 { // MORE_COMPONENTS
			break
		}
	}
	return out
}

func remapComposite(glyph []byte, mapping map[uint16]uint16) []byte {
	if len(glyph) < 10 || int16(binary.BigEndian.Uint16(glyph[0:2])) >= 0 {
		return glyph
	}
	out := append([]byte(nil), glyph...)
	p := 10
	for p+4 <= len(out) {
		flags := binary.BigEndian.Uint16(out[p : p+2])
		compOff := p + 2
		old := binary.BigEndian.Uint16(out[compOff : compOff+2])
		if nw, ok := mapping[old]; ok {
			binary.BigEndian.PutUint16(out[compOff:compOff+2], nw)
		}
		p += 4
		if flags&0x0001 != 0 {
			p += 4
		} else {
			p += 2
		}
		if flags&0x0008 != 0 {
			p += 2
		} else if flags&0x0040 != 0 {
			p += 4
		} else if flags&0x0080 != 0 {
			p += 8
		}
		if flags&0x0020 == 0 {
			break
		}
	}
	return out
}

type subsetResult struct {
	font      []byte
	cidByRune map[rune]uint16
	runeByCID map[uint16]rune
	widths    map[uint16]int // CID -> 千分比宽度
}

// subset 为 runes 生成只含所需字形的 TTF 子集；返回的 CID 采用新字形编号（>= 1）。
func (f *ttfFont) subset(runes []rune) (*subsetResult, error) {
	unique := make([]rune, 0, len(runes))
	seenRune := make(map[rune]bool, len(runes))
	for _, r := range runes {
		if seenRune[r] {
			continue
		}
		seenRune[r] = true
		unique = append(unique, r)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })

	needed := map[uint16]bool{0: true}
	var addGlyph func(gid uint16)
	addGlyph = func(gid uint16) {
		if needed[gid] {
			return
		}
		needed[gid] = true
		for _, comp := range compositeComponents(f.glyphData(gid)) {
			addGlyph(comp)
		}
	}
	// 字形 0（.notdef）始终保留，并包含其复合依赖。
	for _, comp := range compositeComponents(f.glyphData(0)) {
		addGlyph(comp)
	}
	oldGIDByRune := make(map[rune]uint16, len(unique))
	var missing []rune
	for _, r := range unique {
		gid := f.glyphIndex(r)
		if gid != 0 && int(gid) < f.numGlyph {
			addGlyph(gid)
		} else {
			gid = 0
			missing = append(missing, r)
		}
		oldGIDByRune[r] = gid
	}

	oldList := make([]uint16, 0, len(needed))
	for gid := range needed {
		oldList = append(oldList, gid)
	}
	sort.Slice(oldList, func(i, j int) bool { return oldList[i] < oldList[j] })
	oldToNew := make(map[uint16]uint16, len(oldList))
	newToOld := make([]uint16, 0, len(oldList)+len(missing))
	for i, old := range oldList {
		oldToNew[old] = uint16(i)
		newToOld = append(newToOld, old)
	}
	next := uint16(len(oldList))
	if next == 0 {
		// 不可能：至少含字形 0
		next = 1
	}
	// 未收录字符分配独立的空字形 CID，保证 ToUnicode 仍可提取该字符。
	missingCID := make(map[rune]uint16, len(missing))
	for _, r := range missing {
		missingCID[r] = next
		newToOld = append(newToOld, 0) // 0 表示合成空字形
		next++
	}
	total := int(next)
	if total > 0xFFFF {
		return nil, errors.New("ttf: too many glyphs")
	}

	newGlyphs := make([][]byte, total)
	advances := make([]uint16, total)
	lsbs := make([]int16, total)
	for newID, oldID := range newToOld {
		if newID == 0 {
			newGlyphs[0] = append([]byte(nil), f.glyphData(0)...)
			advances[0] = f.advance(0)
			lsbs[0] = f.lsb(0)
			continue
		}
		// 区分合成空字形与真实字形 0 的依赖：newToOld[newID] 为 0 且不是 old 0 本身时，
		// 真实 old 0 已映射到 newID 0，因此这里 0 只可能是合成空字形。
		if oldID == 0 {
			advances[newID] = f.unitsPer
			lsbs[newID] = 0
			continue
		}
		data := f.glyphData(oldID)
		if len(data) > 0 {
			newGlyphs[newID] = remapComposite(append([]byte(nil), data...), oldToNew)
		}
		advances[newID] = f.advance(oldID)
		lsbs[newID] = f.lsb(oldID)
	}

	cidByRune := make(map[rune]uint16, len(unique))
	runeByCID := make(map[uint16]rune, len(unique))
	cidForOld := make(map[uint16]uint16, len(oldList))
	for old, nw := range oldToNew {
		if old == 0 {
			continue
		}
		cidForOld[old] = nw
	}
	for _, r := range unique {
		old := oldGIDByRune[r]
		if old != 0 {
			cid := cidForOld[old]
			cidByRune[r] = cid
			if _, exists := runeByCID[cid]; !exists {
				runeByCID[cid] = r
			}
		} else {
			cid := missingCID[r]
			cidByRune[r] = cid
			runeByCID[cid] = r
		}
	}

	widths := make(map[uint16]int, total)
	for cid := 0; cid < total; cid++ {
		widths[uint16(cid)] = int((uint32(advances[cid])*1000 + uint32(f.unitsPer)/2) / uint32(f.unitsPer))
	}

	// 重建 TTF 表。
	rebuild := make(map[string][]byte, 12)
	head := append([]byte(nil), f.tableData("head")...)
	if len(head) < 54 {
		return nil, errors.New("ttf: invalid head table")
	}
	binary.BigEndian.PutUint32(head[8:12], 0)  // checkSumAdjustment 先置零
	binary.BigEndian.PutUint16(head[50:52], 1) // 统一使用长 loca
	rebuild["head"] = head

	hhea := append([]byte(nil), f.tableData("hhea")...)
	if len(hhea) < 36 {
		return nil, errors.New("ttf: invalid hhea table")
	}
	binary.BigEndian.PutUint16(hhea[34:36], uint16(total))
	rebuild["hhea"] = hhea

	maxp := append([]byte(nil), f.tableData("maxp")...)
	if len(maxp) < 6 {
		return nil, errors.New("ttf: invalid maxp table")
	}
	binary.BigEndian.PutUint16(maxp[4:6], uint16(total))
	rebuild["maxp"] = maxp

	hmtx := make([]byte, total*4)
	for i := 0; i < total; i++ {
		binary.BigEndian.PutUint16(hmtx[i*4:i*4+2], advances[i])
		binary.BigEndian.PutUint16(hmtx[i*4+2:i*4+4], uint16(lsbs[i]))
	}
	rebuild["hmtx"] = hmtx

	glyf := make([]byte, 0, 1024)
	loca := make([]uint32, total+1)
	for i := 0; i < total; i++ {
		loca[i] = uint32(len(glyf))
		glyf = append(glyf, newGlyphs[i]...)
		for len(glyf)%4 != 0 {
			glyf = append(glyf, 0)
		}
	}
	loca[total] = uint32(len(glyf))
	locaBytes := make([]byte, (total+1)*4)
	for i, off := range loca {
		binary.BigEndian.PutUint32(locaBytes[i*4:i*4+4], off)
	}
	rebuild["glyf"] = glyf
	rebuild["loca"] = locaBytes

	// 用最小 cmap 覆盖所用字符（PDF 的 CID 字体并不依赖 cmap，但保持 TTF 合法）。
	cmapMap := make(map[uint32]uint16, len(unique))
	hasNonBMP := false
	for _, r := range unique {
		if r > 0xFFFF {
			hasNonBMP = true
		}
		if r >= 0 && r <= 0x10FFFF {
			cmapMap[uint32(r)] = cidByRune[r]
		}
	}
	if hasNonBMP {
		rebuild["cmap"] = buildCmap12(cmapMap)
	} else {
		rebuild["cmap"] = buildCmap4(cmapMap)
	}

	for _, tag := range []string{"OS/2", "name", "post", "cvt ", "fpgm", "gasp", "prep"} {
		if ref, ok := f.tables[tag]; ok {
			rebuild[tag] = append([]byte(nil), f.data[ref.offset:ref.offset+ref.length]...)
		}
	}

	fontBytes, err := assembleTTF(rebuild)
	if err != nil {
		return nil, err
	}
	return &subsetResult{
		font:      fontBytes,
		cidByRune: cidByRune,
		runeByCID: runeByCID,
		widths:    widths,
	}, nil
}

func (f *ttfFont) tableData(tag string) []byte {
	ref, ok := f.tables[tag]
	if !ok {
		return nil
	}
	return f.data[ref.offset : ref.offset+ref.length]
}

func buildCmap4(m map[uint32]uint16) []byte {
	type seg struct {
		c     uint16
		cid   uint16
		delta uint16
	}
	segs := make([]seg, 0, len(m)+1)
	for c, cid := range m {
		if c > 0xFFFE {
			continue
		}
		ch := uint16(c)
		segs = append(segs, seg{c: ch, cid: cid, delta: uint16(int(cid) - int(ch))})
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].c < segs[j].c })
	segs = append(segs, seg{c: 0xFFFF, delta: 1})
	segCount := len(segs)
	length := 16 + 8*segCount
	if length > 0xFFFF {
		// 极端字符数：退化为只含少量映射的合法表（PDF 文本提取不依赖 cmap）。
		segs = []seg{{c: 0xFFFF, delta: 1}}
		segCount = 1
		length = 16 + 8*segCount
	}
	sub := make([]byte, 0, length)
	appendU16 := func(v uint16) {
		sub = append(sub, byte(v>>8), byte(v))
	}
	appendU16(4)
	appendU16(uint16(length))
	appendU16(0)
	appendU16(uint16(segCount * 2))
	// searchRange / entrySelector / rangeShift
	pow := 1
	entry := 0
	for pow*2 <= segCount {
		pow *= 2
		entry++
	}
	appendU16(uint16(pow * 2))
	appendU16(uint16(entry))
	appendU16(uint16(segCount*2 - pow*2))
	for _, s := range segs {
		appendU16(s.c)
	}
	appendU16(0) // reservedPad
	for _, s := range segs {
		appendU16(s.c)
	}
	for _, s := range segs {
		appendU16(s.delta)
	}
	for i := 0; i < segCount; i++ {
		appendU16(0)
	}
	// cmap 头：两条 encoding record 指向同一 format4 子表。
	out := make([]byte, 20+len(sub))
	binary.BigEndian.PutUint16(out[0:2], 0)
	binary.BigEndian.PutUint16(out[2:4], 2)
	binary.BigEndian.PutUint16(out[4:6], 0)    // platform 0
	binary.BigEndian.PutUint16(out[6:8], 3)    // encoding 3 (Unicode BMP)
	binary.BigEndian.PutUint32(out[8:12], 20)  // offset
	binary.BigEndian.PutUint16(out[12:14], 3)  // platform 3
	binary.BigEndian.PutUint16(out[14:16], 1)  // encoding 1 (Windows Unicode BMP)
	binary.BigEndian.PutUint32(out[16:20], 20) // offset
	copy(out[20:], sub)
	return out
}

func buildCmap12(m map[uint32]uint16) []byte {
	type point struct {
		c   uint32
		cid uint16
	}
	pts := make([]point, 0, len(m))
	for c, cid := range m {
		pts = append(pts, point{c: c, cid: cid})
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].c < pts[j].c })
	type group struct {
		start, end, startGID uint32
	}
	var groups []group
	for _, p := range pts {
		if len(groups) > 0 {
			g := &groups[len(groups)-1]
			if p.c == g.end+1 && uint32(p.cid) == g.startGID+(p.c-g.start) {
				g.end = p.c
				continue
			}
		}
		groups = append(groups, group{start: p.c, end: p.c, startGID: uint32(p.cid)})
	}
	length := 16 + 12*len(groups)
	out := make([]byte, 20+length)
	binary.BigEndian.PutUint16(out[0:2], 0)
	binary.BigEndian.PutUint16(out[2:4], 2)
	binary.BigEndian.PutUint16(out[4:6], 0)    // platform 0
	binary.BigEndian.PutUint16(out[6:8], 4)    // encoding 4 (Unicode full repertoire)
	binary.BigEndian.PutUint32(out[8:12], 20)  // offset
	binary.BigEndian.PutUint16(out[12:14], 3)  // platform 3
	binary.BigEndian.PutUint16(out[14:16], 10) // encoding 10 (Windows Unicode full)
	binary.BigEndian.PutUint32(out[16:20], 20) // offset
	sub := out[20:]
	binary.BigEndian.PutUint16(sub[0:2], 12)
	binary.BigEndian.PutUint16(sub[2:4], 0)
	binary.BigEndian.PutUint32(sub[4:8], uint32(length))
	binary.BigEndian.PutUint32(sub[8:12], 0)
	binary.BigEndian.PutUint32(sub[12:16], uint32(len(groups)))
	for i, g := range groups {
		off := 16 + i*12
		binary.BigEndian.PutUint32(sub[off:off+4], g.start)
		binary.BigEndian.PutUint32(sub[off+4:off+8], g.end)
		binary.BigEndian.PutUint32(sub[off+8:off+12], g.startGID)
	}
	return out
}

func tableChecksum(data []byte) uint32 {
	var sum uint32
	n := len(data)
	for i := 0; i < n; i += 4 {
		var word [4]byte
		copy(word[:], data[i:min(i+4, n)])
		sum += binary.BigEndian.Uint32(word[:])
	}
	return sum
}

// assembleTTF 按 TrueType 规范组装表目录、校验和与 head.checkSumAdjustment。
func assembleTTF(tables map[string][]byte) ([]byte, error) {
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	numTables := len(tags)
	if numTables == 0 {
		return nil, errors.New("ttf: empty subset")
	}
	pow := 1
	entry := 0
	for pow*2 <= numTables {
		pow *= 2
		entry++
	}
	header := make([]byte, 12)
	binary.BigEndian.PutUint32(header[0:4], 0x00010000)
	binary.BigEndian.PutUint16(header[4:6], uint16(numTables))
	binary.BigEndian.PutUint16(header[6:8], uint16(pow*16))
	binary.BigEndian.PutUint16(header[8:10], uint16(entry))
	binary.BigEndian.PutUint16(header[10:12], uint16(numTables*16-pow*16))

	dirSize := 12 + numTables*16
	out := make([]byte, dirSize)
	copy(out, header)
	offset := dirSize
	headOffset := -1
	for i, tag := range tags {
		data := tables[tag]
		for offset%4 != 0 {
			out = append(out, 0)
			offset++
		}
		recOff := 12 + i*16
		copy(out[recOff:recOff+4], tag)
		binary.BigEndian.PutUint32(out[recOff+4:recOff+8], tableChecksum(data))
		binary.BigEndian.PutUint32(out[recOff+8:recOff+12], uint32(offset))
		binary.BigEndian.PutUint32(out[recOff+12:recOff+16], uint32(len(data)))
		if tag == "head" {
			headOffset = offset
		}
		out = append(out, data...)
		offset += len(data)
	}
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	if headOffset < 0 || headOffset+12 > len(out) {
		return nil, errors.New("ttf: missing head in subset")
	}
	total := tableChecksum(out)
	adj := uint32(0xB1B0AFBA) - total
	binary.BigEndian.PutUint32(out[headOffset+8:headOffset+12], adj)
	return out, nil
}

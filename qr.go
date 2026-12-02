package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
)

// Generación de códigos QR usando únicamente la librería estándar de Go.
// La lógica del encoder está adaptada de Nayuki's QR Code generator (licencia MIT):
// https://www.nayuki.io/page/qr-code-generator-library
// Se usa modo byte, nivel de corrección M y versiones 1 a 10 (suficiente para URLs de LAN).

const qrMaxVersion = 10

// ECC_CODEWORDS_PER_BLOCK y NUM_ERROR_CORRECTION_BLOCKS para nivel M, índice = versión.
var qrECCPerBlock = [...]int{-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26}
var qrNumBlocks = [...]int{-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5}

var qrFinderPattern1 = [11]bool{true, false, true, true, true, false, true, false, false, false, false}
var qrFinderPattern2 = [11]bool{false, false, false, false, true, false, true, true, true, false, true}

func qrAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func qrMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func qrMin(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func qrGetBit(x, i int) bool {
	return ((x >> uint(i)) & 1) != 0
}

// Cantidad de módulos de datos (sin contar los de corrección de errores).
func qrNumRawDataModules(ver int) int {
	result := (16*ver+128)*ver + 64
	if ver >= 2 {
		numAlign := ver/7 + 2
		result -= (25*numAlign-10)*numAlign - 55
		if ver >= 7 {
			result -= 36
		}
	}
	return result
}

// ---------- Buffer de bits ----------

type qrBits struct {
	bits []bool
}

func (b *qrBits) append(val uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		b.bits = append(b.bits, ((val>>uint(i))&1) != 0)
	}
}

func (b *qrBits) length() int {
	return len(b.bits)
}

func (b *qrBits) toBytes() []byte {
	out := make([]byte, (len(b.bits)+7)/8)
	for i, bit := range b.bits {
		if bit {
			out[i/8] |= 1 << uint(7-i%8)
		}
	}
	return out
}

// ---------- Reed-Solomon ----------

func qrGFMultiply(x, y byte) byte {
	z := 0
	xi, yi := int(x), int(y)
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x11D)
		z ^= ((yi >> uint(i)) & 1) * xi
	}
	return byte(z)
}

func qrDivisor(degree int) []byte {
	result := make([]byte, degree)
	result[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < len(result); j++ {
			result[j] = qrGFMultiply(result[j], root)
			if j+1 < len(result) {
				result[j] ^= result[j+1]
			}
		}
		root = qrGFMultiply(root, 2)
	}
	return result
}

func qrRemainder(data, divisor []byte) []byte {
	result := make([]byte, len(divisor))
	for _, b := range data {
		factor := b ^ result[0]
		copy(result, result[1:])
		result[len(result)-1] = 0
		for i := range result {
			result[i] ^= qrGFMultiply(divisor[i], factor)
		}
	}
	return result
}

// Devuelve la versión elegida y los codewords ya intercalados con su ECC.
func qrEncodeData(text string) (int, []byte, error) {
	data := []byte(text)

	ver := 0
	for v := 1; v <= qrMaxVersion; v++ {
		capBits := (qrNumRawDataModules(v)/8-qrECCPerBlock[v]*qrNumBlocks[v]) * 8
		countBits := 8
		if v >= 10 {
			countBits = 16
		}
		if 4+countBits+len(data)*8 <= capBits {
			ver = v
			break
		}
	}
	if ver == 0 {
		return 0, nil, errors.New("QR: el texto es demasiado largo")
	}

	capBits := (qrNumRawDataModules(ver)/8-qrECCPerBlock[ver]*qrNumBlocks[ver]) * 8

	var bits qrBits
	bits.append(4, 4) // modo byte
	countBits := 8
	if ver >= 10 {
		countBits = 16
	}
	bits.append(uint32(len(data)), countBits)
	for _, b := range data {
		bits.append(uint32(b), 8)
	}

	bits.append(0, qrMin(4, capBits-bits.length()))
	bits.append(0, (8-bits.length()%8)%8)
	for i := 0; bits.length() < capBits; i++ {
		if i%2 == 0 {
			bits.append(0xEC, 8)
		} else {
			bits.append(0x11, 8)
		}
	}

	raw := bits.toBytes()
	numBlocks := qrNumBlocks[ver]
	eccLen := qrECCPerBlock[ver]
	rawLen := qrNumRawDataModules(ver) / 8
	numShort := numBlocks - rawLen%numBlocks
	shortBlockLen := rawLen / numBlocks

	divisor := qrDivisor(eccLen)
	dataBlocks := make([][]byte, numBlocks)
	eccBlocks := make([][]byte, numBlocks)
	k := 0
	for i := 0; i < numBlocks; i++ {
		datLen := shortBlockLen - eccLen
		if i >= numShort {
			datLen++
		}
		block := append([]byte(nil), raw[k:k+datLen]...)
		k += datLen
		dataBlocks[i] = block
		eccBlocks[i] = qrRemainder(block, divisor)
	}

	// Intercalado: primero todos los bytes de datos, luego todos los de ECC.
	result := make([]byte, 0, rawLen)
	maxDataLen := 0
	for _, block := range dataBlocks {
		maxDataLen = qrMax(maxDataLen, len(block))
	}
	for i := 0; i < maxDataLen; i++ {
		for j := 0; j < numBlocks; j++ {
			if i < len(dataBlocks[j]) {
				result = append(result, dataBlocks[j][i])
			}
		}
	}
	for i := 0; i < eccLen; i++ {
		for j := 0; j < numBlocks; j++ {
			result = append(result, eccBlocks[j][i])
		}
	}
	return ver, result, nil
}

// ---------- Matriz ----------

type qrMatrix struct {
	size    int
	modules [][]bool
	isFunc  [][]bool
}

func (q *qrMatrix) setFunc(x, y int, dark bool) {
	if x < 0 || x >= q.size || y < 0 || y >= q.size {
		return
	}
	q.modules[y][x] = dark
	q.isFunc[y][x] = true
}

func (q *qrMatrix) drawFinder(x, y int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			dist := qrMax(qrAbs(dx), qrAbs(dy))
			q.setFunc(x+dx, y+dy, dist != 2 && dist != 4)
		}
	}
}

func (q *qrMatrix) drawAlignment(x, y int) {
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			q.setFunc(x+dx, y+dy, qrMax(qrAbs(dx), qrAbs(dy)) != 1)
		}
	}
}

func qrAlignmentPositions(ver int) []int {
	if ver == 1 {
		return []int{}
	}
	num := ver/7 + 2
	step := 0
	if ver == 32 {
		step = 26
	} else {
		step = (ver*4+num*2+1)/(num*2-2)*2
	}
	result := make([]int, num)
	result[0] = 6
	pos := ver*4 + 17 - 7
	for i := num - 1; i >= 1; i-- {
		result[i] = pos
		pos -= step
	}
	return result
}

func (q *qrMatrix) drawFormatBits(mask int) {
	data := mask // El nivel M tiene bits de formato 000.
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412

	for i := 0; i <= 5; i++ {
		q.setFunc(8, i, qrGetBit(bits, i))
	}
	q.setFunc(8, 7, qrGetBit(bits, 6))
	q.setFunc(8, 8, qrGetBit(bits, 7))
	q.setFunc(7, 8, qrGetBit(bits, 8))
	for i := 9; i < 15; i++ {
		q.setFunc(14-i, 8, qrGetBit(bits, i))
	}

	for i := 0; i < 8; i++ {
		q.setFunc(q.size-1-i, 8, qrGetBit(bits, i))
	}
	for i := 8; i < 15; i++ {
		q.setFunc(8, q.size-15+i, qrGetBit(bits, i))
	}
	q.setFunc(8, q.size-8, true) // módulo oscuro
}

func (q *qrMatrix) drawVersion(ver int) {
	rem := ver
	for i := 0; i < 12; i++ {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	bits := ver<<12 | rem
	for i := 0; i < 18; i++ {
		bit := qrGetBit(bits, i)
		a := q.size - 11 + i%3
		b := i / 3
		q.setFunc(a, b, bit)
		q.setFunc(b, a, bit)
	}
}

func (q *qrMatrix) drawFunctionPatterns(ver int) {
	for i := 0; i < q.size; i++ {
		q.setFunc(6, i, i%2 == 0)
		q.setFunc(i, 6, i%2 == 0)
	}
	q.drawFinder(3, 3)
	q.drawFinder(q.size-4, 3)
	q.drawFinder(3, q.size-4)

	positions := qrAlignmentPositions(ver)
	last := len(positions) - 1
	for i, x := range positions {
		for j, y := range positions {
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			q.drawAlignment(x, y)
		}
	}
	q.drawFormatBits(0)
	if ver >= 7 {
		q.drawVersion(ver)
	}
}

func (q *qrMatrix) drawCodewords(data []byte) {
	i := 0
	bitLen := len(data) * 8
	for right := q.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < q.size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				upward := ((right + 1) & 2) == 0
				y := vert
				if upward {
					y = q.size - 1 - vert
				}
				if !q.isFunc[y][x] && i < bitLen {
					q.modules[y][x] = qrGetBit(int(data[i>>3]), 7-(i&7))
					i++
				}
			}
		}
	}
}

func (q *qrMatrix) applyMask(mask int) {
	for y := 0; y < q.size; y++ {
		for x := 0; x < q.size; x++ {
			if q.isFunc[y][x] {
				continue
			}
			invert := false
			switch mask {
			case 0:
				invert = (x+y)%2 == 0
			case 1:
				invert = y%2 == 0
			case 2:
				invert = x%3 == 0
			case 3:
				invert = (x+y)%3 == 0
			case 4:
				invert = (y/2+x/3)%2 == 0
			case 5:
				invert = (x*y)%2+(x*y)%3 == 0
			case 6:
				invert = ((x*y)%2+(x*y)%3)%2 == 0
			case 7:
				invert = ((x+y)%2+(x*y)%3)%2 == 0
			}
			if invert {
				q.modules[y][x] = !q.modules[y][x]
			}
		}
	}
}

func qrMatch11(win []bool) bool {
	ok := true
	for i := 0; i < 11; i++ {
		if win[i] != qrFinderPattern1[i] {
			ok = false
			break
		}
	}
	if ok {
		return true
	}
	for i := 0; i < 11; i++ {
		if win[i] != qrFinderPattern2[i] {
			return false
		}
	}
	return true
}

func (q *qrMatrix) penaltyScore() int {
	result := 0
	n := q.size

	// Regla 1: corridas de 5 o más módulos del mismo color (filas y columnas).
	for y := 0; y < n; y++ {
		run := 1
		for x := 1; x < n; x++ {
			if q.modules[y][x] == q.modules[y][x-1] {
				run++
				if run == 5 {
					result += 3
				} else if run > 5 {
					result++
				}
			} else {
				run = 1
			}
		}
	}
	for x := 0; x < n; x++ {
		run := 1
		for y := 1; y < n; y++ {
			if q.modules[y][x] == q.modules[y-1][x] {
				run++
				if run == 5 {
					result += 3
				} else if run > 5 {
					result++
				}
			} else {
				run = 1
			}
		}
	}

	// Regla 2: bloques 2x2 del mismo color.
	for y := 0; y < n-1; y++ {
		for x := 0; x < n-1; x++ {
			c := q.modules[y][x]
			if c == q.modules[y][x+1] && c == q.modules[y+1][x] && c == q.modules[y+1][x+1] {
				result += 3
			}
		}
	}

	// Regla 3: patrones tipo finder (10111010000 / 00001011101).
	win := make([]bool, 11)
	for y := 0; y < n; y++ {
		for x := 0; x+11 <= n; x++ {
			copy(win, q.modules[y][x:x+11])
			if qrMatch11(win) {
				result += 40
			}
		}
	}
	for x := 0; x < n; x++ {
		for y := 0; y+11 <= n; y++ {
			for i := 0; i < 11; i++ {
				win[i] = q.modules[y+i][x]
			}
			if qrMatch11(win) {
				result += 40
			}
		}
	}

	// Regla 4: equilibrio entre módulos claros y oscuros.
	dark := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if q.modules[y][x] {
				dark++
			}
		}
	}
	total := n * n
	k := (qrAbs(dark*20-total*10) + total - 1) / total - 1
	result += k * 10

	return result
}

func qrGenerateMatrix(text string) ([][]bool, error) {
	ver, data, err := qrEncodeData(text)
	if err != nil {
		return nil, err
	}

	size := ver*4 + 17
	q := &qrMatrix{
		size:    size,
		modules: make([][]bool, size),
		isFunc:  make([][]bool, size),
	}
	for i := 0; i < size; i++ {
		q.modules[i] = make([]bool, size)
		q.isFunc[i] = make([]bool, size)
	}

	q.drawFunctionPatterns(ver)
	q.drawCodewords(data)

	bestMask, bestPenalty := 0, 0
	for mask := 0; mask < 8; mask++ {
		q.drawFormatBits(mask)
		q.applyMask(mask)
		p := q.penaltyScore()
		q.applyMask(mask) // deshacer para probar la siguiente máscara
		if mask == 0 || p < bestPenalty {
			bestMask, bestPenalty = mask, p
		}
	}
	q.drawFormatBits(bestMask)
	q.applyMask(bestMask)

	return q.modules, nil
}

// qrPNG genera el QR como PNG en memoria, con zona de silencio y escalado entero.
func qrPNG(text string, scale, border int) ([]byte, error) {
	modules, err := qrGenerateMatrix(text)
	if err != nil {
		return nil, err
	}
	n := len(modules)
	if scale < 1 {
		scale = 1
	}
	if border < 0 {
		border = 0
	}
	w := (n + 2*border) * scale
	img := image.NewRGBA(image.Rect(0, 0, w, w))
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			mx, my := x/scale-border, y/scale-border
			dark := mx >= 0 && mx < n && my >= 0 && my < n && modules[my][mx]
			c := color.White
			if dark {
				c = color.Black
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

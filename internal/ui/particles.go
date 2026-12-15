package ui

// 播放页的粒子视觉：全部画在字符层里（半块像素 + 彩色字符），
// 不再往终端发位图，也就没有整帧重绘之外的补画乱码。
// 所有图案都是帧号 frame 的纯函数：暂停时 frame 不推进，画面自然定格。

import (
	"fmt"
	"math"
	"strings"
)

// sinTable / cosTable 是 256 步的三角查表，粒子轨道用整数相位取模。
var sinTable, cosTable [256]float64

func init() {
	for i := 0; i < 256; i++ {
		a := 2 * math.Pi * float64(i) / 256
		sinTable[i] = math.Sin(a)
		cosTable[i] = math.Cos(a)
	}
}

// hsvRGB 把色相 [0,360)、饱和度、明度转成 0~255 的 RGB。
func hsvRGB(h, s, v float64) (uint8, uint8, uint8) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := v - c
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return uint8((r + m) * 255), uint8((g + m) * 255), uint8((b + m) * 255)
}

// stageCell 是视觉区里的一个字符格：上下两个半块像素，或一个粒子字符。
type stageCell struct {
	top, bottom [3]float64 // 0~255 的颜色
	has         bool       // 这一格有内容（否则画空格）
	glyph       string     // 非空时直接画字符（轨道粒子、音符）
	bold        bool
}

// renderVisualStage 画一屏视觉区：旋转色相的粒子圆盘、环绕轨道粒子、
// 扩散光环与上升音符。rows 为字符行数，cols 为可用列宽。
func renderVisualStage(frame, cols, rows int, playing bool, hueSeed float64) []string {
	if cols < 8 || rows < 4 {
		return nil
	}
	if !playing {
		// 暂停 / 未播放：冻结帧参数，圆盘色相与轨道都不随 frame 变化，画面定格。
		frame = 0
	}
	canvas := make([]stageCell, rows*cols)
	put := func(y, x int, c stageCell) {
		if y < 0 || y >= rows || x < 0 || x >= cols {
			return
		}
		canvas[y*cols+x] = c
	}
	cx, cy := float64(cols)/2, float64(rows) // 盘心：像素坐标（行高按 2 倍算）
	// 半径受行列两侧约束，留一圈给轨道粒子与光环。
	rx := math.Min(float64(cols)/2-3, float64(rows)*2-3)
	rx = math.Max(rx, 3)
	ry := rx / 2 // 字符高约为宽的两倍，纵向半径减半才像正圆
	pulse := 0.0
	if playing {
		pulse = 0.06 * sinTable[(frame*7)&255]
	}

	// 1) 圆盘：半块像素逐格画，色相随角度与时间旋转。
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			drawn := false
			var top, bottom [3]float64
			for k := 0; k < 2; k++ {
				py := float64(y*2+k) - cy
				px := float64(x) + 0.5 - cx
				d := math.Hypot(px/rx, py/ry) + pulse
				if d > 1 {
					continue
				}
				hue := hueSeed + math.Atan2(py, px)*180/math.Pi + float64(frame)*3
				v := 0.30 + 0.55*(1-d)
				// 唱片纹：同心圆上叠一层轻微明暗。
				v *= 1 + 0.10*math.Sin(d*26)
				// 中心孔。
				if d < 0.16 {
					v = 0.10
				}
				r, g, b := hsvRGB(hue, 0.72, v)
				c := [3]float64{float64(r), float64(g), float64(b)}
				if k == 0 {
					top = c
				} else {
					bottom = c
				}
				drawn = true
			}
			if drawn {
				put(y, x, stageCell{top: top, bottom: bottom, has: true})
			}
		}
	}

	// 2) 扩散光环：一圈虚线随时间从盘缘向外淡出。
	if playing {
		t := float64(frame%28) / 28
		or := rx * (1.08 + 0.5*t)
		alpha := 1 - t
		for i := 0; i < 48; i++ {
			ph := (i*256/48 + frame*3) & 255
			x := int(math.Round(cx + or*cosTable[ph]))
			y := int(math.Round(cy + or/2*sinTable[ph]))
			if x < 0 || x >= cols || y < 0 || y >= rows || canvas[y*cols+x].has {
				continue
			}
			ch, v := ".", 0.35+0.55*alpha
			if i%6 == 0 {
				ch, v = "o", 0.5+0.5*alpha
			}
			r, g, b := hsvRGB(hueSeed+float64(i)*7, 0.45, v)
			put(y, x, stageCell{has: true, glyph: ch,
				top: [3]float64{float64(r), float64(g), float64(b)}})
		}
	}

	// 3) 轨道粒子：绕椭圆轨道旋转的亮色字符。
	for i := 0; i < 14; i++ {
		ph := (i * 256 / 14)
		if playing {
			ph += frame * 2
		}
		ph &= 255
		wob := 0.10 * sinTable[(frame*5+i*17)&255]
		orx := rx * (1.18 + wob)
		x := int(math.Round(cx + orx*cosTable[ph]))
		y := int(math.Round(cy + orx/2*sinTable[ph]))
		if x < 0 || x >= cols || y < 0 || y >= rows {
			continue
		}
		glyphs := []string{".", "o", "O", "+"}
		r, g, b := hsvRGB(hueSeed+float64(frame)*2+float64(i)*26, 0.8, 0.95)
		put(y, x, stageCell{has: true, glyph: glyphs[i%len(glyphs)], bold: i%3 == 0,
			top: [3]float64{float64(r), float64(g), float64(b)}})
	}

	// 4) 上升音符：从盘下方升起，左右摆动，越靠上越淡。
	if playing {
		for i := 0; i < 7; i++ {
			life := float64((frame + i*11) % 44)
			yf := float64(rows-1) - life*float64(rows)/44
			phase := int(life*18) & 255
			side := float64(i%2*2 - 1)
			xf := cx + side*(rx*0.72) + 1.6*sinTable[phase]
			x := int(math.Round(xf))
			y := int(math.Round(yf))
			if x < 0 || x >= cols || y < 0 || y >= rows || canvas[y*cols+x].has {
				continue
			}
			fade := life / 44 // 0 在最下方，越接近 1 越高越淡
			v := 0.9 - 0.65*fade
			glyph := []string{"*", "+", "~"}[i%3]
			r, g, b := hsvRGB(hueSeed+float64(i)*40, 0.65, v)
			put(y, x, stageCell{has: true, glyph: glyph,
				top: [3]float64{float64(r), float64(g), float64(b)}})
		}
	}

	// 落笔成行：有内容的格子画半块真彩，粒子直接画字符。
	out := make([]string, rows)
	for y := 0; y < rows; y++ {
		var sb strings.Builder
		sb.Grow(cols * 24)
		for x := 0; x < cols; x++ {
			c := canvas[y*cols+x]
			switch {
			case !c.has:
				sb.WriteByte(' ')
			case c.glyph != "":
				weight := 22
				if c.bold {
					weight = 1
				}
				sb.WriteString(fmt.Sprintf("\x1b[%d;38;2;%d;%d;%dm%s\x1b[0m",
					weight,
					roundByte(c.top[0]), roundByte(c.top[1]), roundByte(c.top[2]), c.glyph))
			default:
				sb.WriteString(fmt.Sprintf("\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀\x1b[0m",
					roundByte(c.top[0]), roundByte(c.top[1]), roundByte(c.top[2]),
					roundByte(c.bottom[0]), roundByte(c.bottom[1]), roundByte(c.bottom[2])))
			}
		}
		out[y] = sb.String()
	}
	return out
}

// visualBox 把粒子视觉装进圆角框，尺寸与旧封面框一致（含边框 w×h）。
// 内部空间太小装不下圆盘时返回 nil，交给调用方兜底。
func visualBox(frame, w, h int, playing bool, hueSeed float64) []string {
	innerW, innerH := w-2, h-2
	rows := renderVisualStage(frame, innerW, innerH, playing, hueSeed)
	if len(rows) != innerH {
		return nil
	}
	lines := make([]string, 0, h)
	lines = append(lines, "╭"+strings.Repeat("─", innerW)+"╮")
	for _, row := range rows {
		lines = append(lines, "│"+row+"│")
	}
	lines = append(lines, "╰"+strings.Repeat("─", innerW)+"╯")
	return lines
}

// spectrumGlyphs 是单行频谱的 8 级方块字符（1/8 到 8/8 高度）。
var spectrumGlyphs = []rune("▁▂▃▄▅▆▇█")

// spectrumColor 返回频谱某一列的颜色：按频率位置沿 青 → 紫 → 玫红 的极光渐变，
// 能量越低越暗，高能量时向白色提亮，让频谱看起来有层次。
func spectrumColor(t, level float64) rgb {
	t = clampFloat(t, 0, 1)
	level = clampFloat(level, 0, 1)
	base := rampAt(t, []rgb{rgbCyan, rgbViolet, rgbPink})
	c := lerpRGB(rgbDim, base, 0.28+0.72*level)
	if level > 0.82 {
		c = lerpRGB(c, rgb{255, 255, 255}, (level-0.82)/0.18*0.35)
	}
	return c
}

// renderSpectrumBar 用真实音频频谱画一行频谱：把 SpectrumBands 个对数频带
// 插值到 width 列，每列按能量选 ▁~█ 方块并沿频率渐变着色。
// 暂停或还没有频谱数据时画一条静止的暗色底线。
func renderSpectrumBar(spec []float64, width int, playing bool) string {
	if width < 4 {
		return ""
	}
	if !playing || len(spec) == 0 {
		return styleFaint.Render(strings.Repeat("▁", width))
	}
	var sb strings.Builder
	sb.Grow(width * 24)
	for c := 0; c < width; c++ {
		pos := 0.0
		if width > 1 {
			pos = float64(c) * float64(len(spec)-1) / float64(width-1)
		}
		i0 := int(pos)
		if i0 > len(spec)-2 {
			i0 = len(spec) - 2
		}
		if i0 < 0 {
			i0 = 0
		}
		level := spec[i0]
		if i0+1 < len(spec) {
			frac := pos - float64(i0)
			level = spec[i0]*(1-frac) + spec[i0+1]*frac
		}
		level = clampFloat(level, 0, 1)
		idx := clampInt(int(level*float64(len(spectrumGlyphs))), 0, len(spectrumGlyphs)-1)
		t := 0.0
		if width > 1 {
			t = float64(c) / float64(width-1)
		}
		sb.WriteString(fgSeq(spectrumColor(t, level), string(spectrumGlyphs[idx])))
	}
	return sb.String()
}

// miniSpectrum 画 width 列的迷你频谱（播放状态行右侧），同样使用真实频谱数据：
// 把频带按列聚成 width 组取组内峰值，低能量列暗、高能量列亮。
func miniSpectrum(spec []float64, width int, playing bool) string {
	if width < 1 {
		return ""
	}
	if !playing || len(spec) == 0 {
		return styleFaint.Render(strings.Repeat("▁", width))
	}
	var sb strings.Builder
	sb.Grow(width * 24)
	n := len(spec)
	for c := 0; c < width; c++ {
		lo := c * n / width
		hi := (c + 1) * n / width
		if hi <= lo {
			hi = lo + 1
		}
		if hi > n {
			hi = n
		}
		level := 0.0
		for i := lo; i < hi; i++ {
			if spec[i] > level {
				level = spec[i]
			}
		}
		level = clampFloat(level, 0, 1)
		idx := clampInt(int(level*float64(len(spectrumGlyphs))), 0, len(spectrumGlyphs)-1)
		t := 0.0
		if width > 1 {
			t = float64(c) / float64(width-1)
		}
		sb.WriteString(fgSeq(spectrumColor(t, level), string(spectrumGlyphs[idx])))
	}
	return sb.String()
}

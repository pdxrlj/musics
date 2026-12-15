package media

// 实时音频频谱：在播放链末端旁路采样，做 2048 点 FFT 后按对数频带汇总成
// SpectrumBands 个 0~1 的能量值，供界面画真实的频谱动画。
//
// 采样在音频协程（beep.Stream 回调）里完成：每次回调只做一次 2048 点 FFT，
// 并带快起慢落的包络平滑；界面线程通过 Snapshot 读取最近一次结果，互不阻塞。

import (
	"math"
	"sync"

	"github.com/gopxl/beep/v2"
)

// SpectrumBands 是频谱快照的频带数量，从低频到高频按对数分布。
const SpectrumBands = 32

const (
	spectrumFFTSize = 2048
	spectrumMinHz   = 40.0
	spectrumMaxHz   = 16000.0
)

// spectrumAnalyzer 维护环形采样缓冲、FFT 旋转因子与平滑后的频带能量。
type spectrumAnalyzer struct {
	sampleRate int
	window     []float64 // Hann 窗
	twCos      []float64 // 旋转因子表（长度 spectrumFFTSize/2）
	twSin      []float64
	ring       []float64 // 最近 spectrumFFTSize 个单声道采样
	pos        int
	filled     int
	re, im     []float64
	bandLo     [SpectrumBands]int
	bandHi     [SpectrumBands]int

	mu    sync.RWMutex
	bands [SpectrumBands]float64
}

func newSpectrumAnalyzer(sampleRate int) *spectrumAnalyzer {
	if sampleRate <= 0 {
		sampleRate = int(speakerSampleRate)
	}
	const n = spectrumFFTSize
	a := &spectrumAnalyzer{
		sampleRate: sampleRate,
		window:     make([]float64, n),
		twCos:      make([]float64, n/2),
		twSin:      make([]float64, n/2),
		ring:       make([]float64, n),
		re:         make([]float64, n),
		im:         make([]float64, n),
	}
	for i := 0; i < n; i++ {
		a.window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
	}
	for k := 0; k < n/2; k++ {
		ang := -2 * math.Pi * float64(k) / float64(n)
		a.twCos[k] = math.Cos(ang)
		a.twSin[k] = math.Sin(ang)
	}
	// 按 40Hz~16kHz 对数分布切分频带，换算成 FFT bin 区间。
	ratio := spectrumMaxHz / spectrumMinHz
	binHz := float64(sampleRate) / float64(n)
	edges := make([]float64, SpectrumBands+1)
	for i := 0; i <= SpectrumBands; i++ {
		f := spectrumMinHz * math.Pow(ratio, float64(i)/float64(SpectrumBands))
		edges[i] = f / binHz
	}
	const maxBin = n/2 - 1
	for i := 0; i < SpectrumBands; i++ {
		lo := int(math.Floor(edges[i]))
		hi := int(math.Ceil(edges[i+1]))
		if lo < 1 {
			lo = 1
		}
		if hi <= lo {
			hi = lo + 1
		}
		if lo > maxBin {
			lo = maxBin
		}
		if hi > maxBin+1 {
			hi = maxBin + 1
		}
		if hi <= lo {
			hi = lo + 1
		}
		a.bandLo[i], a.bandHi[i] = lo, hi
	}
	return a
}

// Feed 喂入一段立体声采样，缓冲够一窗后计算一次频谱并更新平滑后的频带能量。
func (a *spectrumAnalyzer) Feed(samples [][2]float64) {
	if len(samples) == 0 {
		return
	}
	const n = spectrumFFTSize
	for _, s := range samples {
		a.ring[a.pos] = (s[0] + s[1]) * 0.5
		a.pos++
		if a.pos >= n {
			a.pos = 0
		}
		if a.filled < n {
			a.filled++
		}
	}
	if a.filled < n {
		return
	}
	for i := 0; i < n; i++ {
		a.re[i] = a.ring[(a.pos+i)%n] * a.window[i]
		a.im[i] = 0
	}
	a.fft()

	// 窗函数（Hann）相干增益为 0.5，幅度换算成实际振幅：amp = 4*|X|/N。
	const ampScale = 4.0 / float64(n)
	var next [SpectrumBands]float64
	for b := 0; b < SpectrumBands; b++ {
		peak := 0.0
		for k := a.bandLo[b]; k < a.bandHi[b]; k++ {
			amp := ampScale * math.Hypot(a.re[k], a.im[k])
			if amp > peak {
				peak = amp
			}
		}
		db := 20 * math.Log10(peak+1e-9)
		// -58dB 以下视为静音，0dB 为满幅。
		v := (db + 58) / 58
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		next[b] = v
	}

	a.mu.Lock()
	for b := 0; b < SpectrumBands; b++ {
		cur, target := a.bands[b], next[b]
		if target > cur {
			cur += (target - cur) * 0.6 // 起得快，跟得上鼓点
		} else {
			cur += (target - cur) * 0.16 // 落得慢，画面更稳
		}
		if cur < 0.01 {
			cur = 0
		}
		a.bands[b] = cur
	}
	a.mu.Unlock()
}

// fft 原地计算 radix-2 FFT（长度固定为 2 的幂）。
func (a *spectrumAnalyzer) fft() {
	const n = spectrumFFTSize
	j := 0
	for i := 1; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			a.re[i], a.re[j] = a.re[j], a.re[i]
			a.im[i], a.im[j] = a.im[j], a.im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		step := n / size
		for i := 0; i < n; i += size {
			for k := 0; k < half; k++ {
				idx := k * step
				wr, wi := a.twCos[idx], a.twSin[idx]
				xr, xi := a.re[i+k+half], a.im[i+k+half]
				tr := xr*wr - xi*wi
				ti := xr*wi + xi*wr
				ur, ui := a.re[i+k], a.im[i+k]
				a.re[i+k], a.im[i+k] = ur+tr, ui+ti
				a.re[i+k+half], a.im[i+k+half] = ur-tr, ui-ti
			}
		}
	}
}

// Snapshot 返回最近一次频谱的副本（低频→高频，0~1）。
func (a *spectrumAnalyzer) Snapshot() []float64 {
	a.mu.RLock()
	out := make([]float64, SpectrumBands)
	copy(out, a.bands[:])
	a.mu.RUnlock()
	return out
}

// spectrumTap 挂在播放链路末端旁路采样，不改变音频数据。
type spectrumTap struct {
	beep.Streamer
	an *spectrumAnalyzer
}

func (t *spectrumTap) Stream(samples [][2]float64) (int, bool) {
	n, ok := t.Streamer.Stream(samples)
	if n > 0 {
		t.an.Feed(samples[:n])
	}
	return n, ok
}

func (t *spectrumTap) Err() error {
	return t.Streamer.Err()
}

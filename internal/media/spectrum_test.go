package media

import (
	"math"
	"testing"
)

// TestSpectrumAnalyzerDetectsSineFrequency 校验真实 FFT 能把 440Hz 正弦波的能量
// 定位到对应频带，而不是随机跳动。
func TestSpectrumAnalyzerDetectsSineFrequency(t *testing.T) {
	const sr = 44100
	an := newSpectrumAnalyzer(sr)
	samples := make([][2]float64, spectrumFFTSize*2)
	for i := range samples {
		v := 0.5 * math.Sin(2*math.Pi*440*float64(i)/float64(sr))
		samples[i] = [2]float64{v, v}
	}
	an.Feed(samples)
	spec := an.Snapshot()
	if len(spec) != SpectrumBands {
		t.Fatalf("频谱长度 %d，期望 %d", len(spec), SpectrumBands)
	}
	best := 0
	for i := range spec {
		if spec[i] > spec[best] {
			best = i
		}
	}
	// 40Hz~16kHz 按 32 段对数切分，440Hz 落在第 12 段附近。
	if best < 10 || best > 15 {
		t.Fatalf("440Hz 峰值应落在中低频带，实际 band %d（%.2f）", best, spec[best])
	}
	if spec[best] < 0.4 {
		t.Fatalf("有效信号频带能量应明显高于底噪，实际 %.2f", spec[best])
	}
	if spec[SpectrumBands-1] >= spec[best]*0.5 {
		t.Fatalf("高频端不应与 440Hz 峰值相当：peak=%.2f high=%.2f", spec[best], spec[SpectrumBands-1])
	}
}

// TestSpectrumAnalyzerSilenceStaysLow 校验静音输入不会产生高能量。
func TestSpectrumAnalyzerSilenceStaysLow(t *testing.T) {
	an := newSpectrumAnalyzer(44100)
	an.Feed(make([][2]float64, spectrumFFTSize))
	spec := an.Snapshot()
	for i, v := range spec {
		if v > 0.05 {
			t.Fatalf("静音时第 %d 频带能量应接近 0，实际 %.3f", i, v)
		}
	}
}

// TestSpectrumSnapshotIsCopy 校验 Snapshot 返回独立副本，外部修改不会污染分析器内部状态。
func TestSpectrumSnapshotIsCopy(t *testing.T) {
	an := newSpectrumAnalyzer(44100)
	an.Feed(make([][2]float64, spectrumFFTSize))
	first := an.Snapshot()
	first[0] = 1
	second := an.Snapshot()
	if second[0] == 1 {
		t.Fatal("Snapshot 应返回副本，不应暴露内部数组")
	}
}

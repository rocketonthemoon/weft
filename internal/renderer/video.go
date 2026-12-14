package renderer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/videoutil"
)

// ErrVideoUnsupported reports that neither browser WebCodecs VideoEncoder nor ffmpeg is available.
var ErrVideoUnsupported = errors.New("video export requires Chrome/Chromium/Edge/WebView2 with WebCodecs or ffmpeg")

const (
	defaultVideoFPS     = 30
	minVideoFPS         = 15
	maxVideoFPS         = 60
	defaultVideoMaxSize = 1920.0
	defaultSingleDurSec = 3.0
	defaultSlideDurSec  = 2.0
	minAutoDurMs        = 1000.0
	maxAutoDurMs        = 10000.0
	maxLoopCacheFrames  = 240 // up to 4s cycle cached as lightweight JPEG Blobs even at 60fps
	videoJPEGQuality    = 92
)

// VideoFrameSpec identifies one artboard or layer to capture in a video export.
type VideoFrameSpec struct {
	ArtboardID string
	NodeID     string
	Width      float64
	Height     float64
}

// VideoOpts configures Renderer.Video.
type VideoOpts struct {
	Frames      []VideoFrameSpec
	Scale       float64 // defaults to 1
	MaxSize     float64 // defaults to 1920
	FPS         int     // defaults to 30 (clamped 15..60)
	DurationSec float64 // <= 0 auto-detects from animations per frame
	Loop        bool    // aligns auto-detected duration to repeating cycles when possible
	Progress    func(done, total int)
}

// VideoResult contains the muxed WebM video bytes and stream metadata.
type VideoResult struct {
	WebM        []byte
	Width       int
	Height      int
	FPS         int
	DurationSec float64
	FrameCount  int
	Codec       string
}

type measuredSegment struct {
	spec        VideoFrameSpec
	clip        Clip
	durationSec float64
	frameCount  int
	isStatic    bool
	cycleFrames int // > 0 when purely periodic and shorter than frameCount
}

func normalizeEvenVideoDims(w, h, scale, maxSize float64) (int, int) {
	if scale <= 0 {
		scale = 1
	}
	if maxSize <= 0 {
		maxSize = defaultVideoMaxSize
	}
	sw := w * scale
	sh := h * scale
	dimMax := math.Max(sw, sh)
	if dimMax > maxSize && dimMax > 0 {
		factor := maxSize / dimMax
		sw *= factor
		sh *= factor
	}
	outW := int(math.Round(sw)) &^ 1
	outH := int(math.Round(sh)) &^ 1
	if outW < 2 {
		outW = 2
	}
	if outH < 2 {
		outH = 2
	}
	return outW, outH
}

func resolveAutoDurationSec(finiteMs, cycleMs float64, singleTarget, loop bool) float64 {
	autoMs := finiteMs
	if cycleMs > 0 {
		adj := cycleMs
		if loop && finiteMs <= 0 && adj < minAutoDurMs {
			// Repeat fast infinite cycles (e.g. 900ms spinner -> 1800ms) so the loop closes cleanly.
			reps := math.Ceil(minAutoDurMs / adj)
			adj *= reps
		}
		if adj > autoMs {
			autoMs = adj
		}
	}
	if autoMs <= 0 {
		if singleTarget {
			return defaultSingleDurSec
		}
		return defaultSlideDurSec
	}
	if autoMs < minAutoDurMs {
		autoMs = minAutoDurMs
	}
	if autoMs > maxAutoDurMs {
		autoMs = maxAutoDurMs
	}
	return autoMs / 1000.0
}

// Video renders one or more artboards/layers across scrubbed animation frames and encodes them into WebM.
func (r *Renderer) Video(ctx context.Context, opts VideoOpts) (VideoResult, error) {
	if len(opts.Frames) == 0 {
		return VideoResult{}, errors.New("renderer.Video: at least one frame target is required")
	}

	fps := opts.FPS
	if fps <= 0 {
		fps = defaultVideoFPS
	}
	if fps < minVideoFPS {
		fps = minVideoFPS
	}
	if fps > maxVideoFPS {
		fps = maxVideoFPS
	}
	scale := opts.Scale
	if scale <= 0 {
		scale = 1
	}
	maxSize := opts.MaxSize
	if maxSize <= 0 {
		maxSize = defaultVideoMaxSize
	}

	var out VideoResult
	err := r.run(ctx, func(ctx context.Context) error {
		encoderActive := false
		defer func() {
			if encoderActive {
				cleanCtx, cancelClean := context.WithTimeout(context.Background(), 200*time.Millisecond)
				_ = r.evaluate(cleanCtx, `try{if(window.__weftVid){window.__weftVid.blobs=[];try{window.__weftVid.enc?.close()}catch{}window.__weftVid=null}}catch{}`, nil)
				cancelClean()
			}
			r.stateMu.Lock()
			r.shown = nil
			r.stateMu.Unlock()
		}()

		single := len(opts.Frames) == 1
		segments := make([]measuredSegment, len(opts.Frames))
		maxW, maxH := 0.0, 0.0
		totalFrames := 0

		for i, f := range opts.Frames {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := r.load(ctx, f.ArtboardID, f.Width, f.Height, loadOpts{}); err != nil {
				return err
			}
			clip, err := r.measureNodeClip(ctx, f.NodeID, f.ArtboardID)
			if err != nil {
				return err
			}
			finiteMs, cycleMs, err := r.detectAnimationTiming(ctx, f.NodeID, f.ArtboardID)
			if err != nil {
				return err
			}
			durSec := opts.DurationSec
			if durSec <= 0 {
				durSec = resolveAutoDurationSec(finiteMs, cycleMs, single, opts.Loop)
			}
			nFrames := max(1, int(math.Round(durSec*float64(fps))))
			isStatic := finiteMs <= 0 && cycleMs <= 0
			cycleFrames := 0
			if finiteMs <= 0 && cycleMs > 0 {
				cf := int(math.Round((cycleMs / 1000.0) * float64(fps)))
				if cf > 0 && cf < nFrames && cf <= maxLoopCacheFrames {
					cycleFrames = cf
				}
			}
			segments[i] = measuredSegment{
				spec:        f,
				clip:        clip,
				durationSec: float64(nFrames) / float64(fps),
				frameCount:  nFrames,
				isStatic:    isStatic,
				cycleFrames: cycleFrames,
			}
			if clip.Width > maxW {
				maxW = clip.Width
			}
			if clip.Height > maxH {
				maxH = clip.Height
			}
			totalFrames += nFrames
		}

		outW, outH := normalizeEvenVideoDims(maxW, maxH, scale, maxSize)
		if opts.Progress != nil {
			opts.Progress(0, totalFrames)
		}

		var webCodecsSupported bool
		var lockedWebCodecsCodec string
		var lockedWebMCodec videoutil.VideoCodec

		if err := r.evaluate(ctx, `typeof VideoEncoder === "function" && typeof VideoFrame === "function"`, &webCodecsSupported); err != nil {
			return err
		}

		var allChunks []videoutil.Chunk
		doneFrames := 0
		baseTimestampUs := int64(0)
		baseFrameIdx := 0

		if webCodecsSupported {
			// Track which artboard was left mounted by Pass 1 to avoid unnecessary reloads, and flush any active
			// encoder before falling back to a full page navigation.
			loadedAb := ""
			loadedW, loadedH := 0.0, 0.0
			if len(segments) > 0 {
				last := segments[len(segments)-1].spec
				loadedAb, loadedW, loadedH = last.ArtboardID, last.Width, last.Height
			}
			flushIfActive := func() error {
				if !encoderActive {
					return nil
				}
				flushed, flushErr := r.flushWebCodecsEncoder(ctx)
				if flushErr != nil {
					return flushErr
				}
				allChunks = append(allChunks, flushed...)
				encoderActive = false
				return nil
			}
			for segIdx, seg := range segments {
				if err := ctx.Err(); err != nil {
					return err
				}
				needLoad := seg.spec.ArtboardID != loadedAb || seg.spec.Width != loadedW || seg.spec.Height != loadedH
				if needLoad {
					if err := r.load(ctx, seg.spec.ArtboardID, seg.spec.Width, seg.spec.Height, loadOpts{
						beforeNavigate: flushIfActive,
					}); err != nil {
						return err
					}
					loadedAb, loadedW, loadedH = seg.spec.ArtboardID, seg.spec.Width, seg.spec.Height
				}
				if !encoderActive {
					codecInfo, encErr := r.initWebCodecsEncoder(ctx, outW, outH, fps, lockedWebCodecsCodec)
					if encErr != nil {
						if segIdx == 0 && errors.Is(encErr, ErrVideoUnsupported) {
							webCodecsSupported = false
							break
						}
						return encErr
					}
					encoderActive = true
					lockedWebCodecsCodec = codecInfo.WebCodecsCodec
					lockedWebMCodec = codecInfo.WebMCodec
				} else if err := r.refreshSegmentScrubber(ctx); err != nil {
					return err
				}

				capScale := math.Min(float64(outW)/seg.clip.Width, float64(outH)/seg.clip.Height)
				if capScale <= 0 {
					capScale = 1
				}
				frameDurUs := int64(1_000_000 / fps)
				keyEvery := max(1, fps*2)

				if seg.isStatic {
					// Fast-path: capture once and encode all N timestamps inside the browser.
					imgBytes, mime, err := r.captureVideoFrame(ctx, seg.clip, capScale)
					if err != nil {
						return err
					}
					if err := r.encodeStaticSegment(ctx, imgBytes, mime, seg.frameCount, fps, keyEvery, baseFrameIdx, baseTimestampUs, !single); err != nil {
						return err
					}
					doneFrames += seg.frameCount
					if opts.Progress != nil {
						opts.Progress(doneFrames, totalFrames)
					}
				} else {
					uniqueFrames := seg.frameCount
					if seg.cycleFrames > 0 {
						uniqueFrames = seg.cycleFrames
					}
					cacheBlobs := seg.cycleFrames > 0

					// Scrub frame 0 synchronously, capture it, then overlap frame i-1 encode with frame i scrub.
					if err := r.scrubFrameSync(ctx, 0); err != nil {
						return err
					}
					prevBytes, prevMime, err := r.captureVideoFrame(ctx, seg.clip, capScale)
					if err != nil {
						return err
					}
					for fi := 1; fi < uniqueFrames; fi++ {
						if err := ctx.Err(); err != nil {
							return err
						}
						prevIdx := fi - 1
						gIdx := baseFrameIdx + prevIdx
						prevTsUs := baseTimestampUs + int64(prevIdx)*1_000_000/int64(fps)
						prevKey := gIdx == 0 || gIdx%keyEvery == 0
						nextTMs := float64(fi) * 1000.0 / float64(fps)
						if err := r.queueAndScrubNext(ctx, prevBytes, prevMime, prevIdx, prevTsUs, frameDurUs, prevKey, !single, cacheBlobs, &nextTMs); err != nil {
							return err
						}
						doneFrames++
						if opts.Progress != nil {
							opts.Progress(doneFrames, totalFrames)
						}
						prevBytes, prevMime, err = r.captureVideoFrame(ctx, seg.clip, capScale)
						if err != nil {
							return err
						}
					}
					// Enqueue the final unique frame before repeating cycles or advancing segment.
					lastIdx := uniqueFrames - 1
					gLastIdx := baseFrameIdx + lastIdx
					lastTsUs := baseTimestampUs + int64(lastIdx)*1_000_000/int64(fps)
					lastKey := gLastIdx == 0 || gLastIdx%keyEvery == 0
					if err := r.queueAndScrubNext(ctx, prevBytes, prevMime, lastIdx, lastTsUs, frameDurUs, lastKey, !single, cacheBlobs, nil); err != nil {
						return err
					}
					doneFrames++
					if opts.Progress != nil {
						opts.Progress(doneFrames, totalFrames)
					}

					if seg.cycleFrames > 0 && seg.frameCount > uniqueFrames {
						if err := r.encodeRepeatedCycles(ctx, uniqueFrames, seg.frameCount, fps, keyEvery, baseFrameIdx, baseTimestampUs, !single); err != nil {
							return err
						}
						doneFrames += seg.frameCount - uniqueFrames
						if opts.Progress != nil {
							opts.Progress(doneFrames, totalFrames)
						}
					}
				}

				baseFrameIdx += seg.frameCount
				baseTimestampUs += int64(seg.frameCount) * 1_000_000 / int64(fps)
			}

			if webCodecsSupported {
				if err := flushIfActive(); err != nil {
					return err
				}
			}
		}

		var webm []byte
		codecUsed := string(lockedWebMCodec)

		if webCodecsSupported {
			totalDurMs := float64(totalFrames) * 1000.0 / float64(fps)
			var err error
			webm, err = videoutil.MuxWebM(videoutil.WebMConfig{
				Width:      outW,
				Height:     outH,
				FPS:        fps,
				Codec:      lockedWebMCodec,
				DurationMs: totalDurMs,
			}, allChunks)
			if err != nil {
				return err
			}
		} else {
			var err error
			webm, err = r.renderViaFFmpeg(ctx, segments, outW, outH, fps, totalFrames, opts.Progress)
			if err != nil {
				return err
			}
			codecUsed = "V_VP8"
		}

		out = VideoResult{
			WebM:        webm,
			Width:       outW,
			Height:      outH,
			FPS:         fps,
			DurationSec: float64(totalFrames) / float64(fps),
			FrameCount:  totalFrames,
			Codec:       codecUsed,
		}
		return nil
	})
	return out, err
}

func (r *Renderer) captureVideoFrame(ctx context.Context, clip Clip, scale float64) ([]byte, string, error) {
	if pg := r.openPage(); pg != nil {
		if jc, ok := pg.(JPEGCapturer); ok {
			b, err := jc.CaptureJPEG(ctx, clip, scale, videoJPEGQuality)
			return b, "image/jpeg", err
		}
		b, err := pg.Capture(ctx, clip, scale)
		return b, "image/png", err
	}
	rawShot, err := r.send(ctx, "Page.captureScreenshot", map[string]any{
		"format":                "jpeg",
		"quality":               videoJPEGQuality,
		"captureBeyondViewport": true,
		"clip": map[string]any{
			"x":      clip.X,
			"y":      clip.Y,
			"width":  clip.Width,
			"height": clip.Height,
			"scale":  scale,
		},
	})
	if err != nil {
		return nil, "", err
	}
	var shotData struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(rawShot, &shotData); err != nil {
		return nil, "", err
	}
	b, err := base64.StdEncoding.DecodeString(shotData.Data)
	return b, "image/jpeg", err
}

func (r *Renderer) measureNodeClip(ctx context.Context, nodeID, artboardID string) (Clip, error) {
	targetID := nodeID
	if targetID == "" {
		targetID = artboardID
	}
	idJSON, _ := json.Marshal(targetID)
	expr := fmt.Sprintf(`(() => {
		const id = %s;
		const el = document.querySelector('[data-layer="' + id + '"], .layer-' + id);
		if (!el) return null;
		const r = el.getBoundingClientRect();
		return { x: r.left + scrollX, y: r.top + scrollY, width: r.width, height: r.height };
	})()`, string(idJSON))
	var got *Clip
	if err := r.evaluate(ctx, expr, &got); err != nil {
		return Clip{}, err
	}
	if got == nil || got.Width < 1 || got.Height < 1 {
		return Clip{}, errors.New("Node has no visible box to capture")
	}
	return *got, nil
}

func (r *Renderer) detectAnimationTiming(ctx context.Context, nodeID, artboardID string) (finiteMs, cycleMs float64, err error) {
	targetID := nodeID
	if targetID == "" {
		targetID = artboardID
	}
	idJSON, _ := json.Marshal(targetID)
	expr := fmt.Sprintf(`(() => {
		const id = %s;
		const root = document.querySelector('[data-layer="' + id + '"], .layer-' + id) || document.body;
		let finiteMs = 0;
		let cycleMs = 0;
		if (document.getAnimations) {
			for (const a of document.getAnimations()) {
				try {
					const target = a.effect && a.effect.target;
					if (target && root && target !== root && !root.contains(target)) continue;
					const t = a.effect && a.effect.getComputedTiming ? a.effect.getComputedTiming() : null;
					if (!t) continue;
					const dur = Number(t.duration) || 0;
					const delay = Math.max(0, Number(t.delay) || 0);
					if (dur <= 0) continue;
					if (t.iterations === Infinity) {
						if (dur > cycleMs) cycleMs = dur;
					} else if (Number.isFinite(t.iterations) && t.iterations > 0) {
						const total = delay + dur * t.iterations;
						if (total > finiteMs) finiteMs = total;
					}
				} catch {}
			}
		}
		if (finiteMs === 0 && cycleMs === 0 && root) {
			const animatedShaders = new Set(["water", "liquid-metal", "gem-smoke", "heatmap", "fluted-glass"]);
			const nodes = [root, ...root.querySelectorAll("[data-weft-shader]")];
			for (const el of nodes) {
				const raw = el.getAttribute && el.getAttribute("data-weft-shader");
				if (!raw) continue;
				try {
					const spec = JSON.parse(raw);
					if (spec && !spec.hidden && (animatedShaders.has(spec.preset) || (spec.params && Number(spec.params.speed) > 0))) {
						cycleMs = 3000;
						break;
					}
				} catch {}
			}
		}
		return { finiteMs, cycleMs };
	})()`, string(idJSON))
	var res struct {
		FiniteMs float64 `json:"finiteMs"`
		CycleMs  float64 `json:"cycleMs"`
	}
	if err := r.evaluate(ctx, expr, &res); err != nil {
		return 0, 0, err
	}
	return res.FiniteMs, res.CycleMs, nil
}

func (r *Renderer) scrubFrameSync(ctx context.Context, tMs float64) error {
	expr := fmt.Sprintf(`(() => {
		const t = %g;
		const st = window.__weftVid;
		const anims = st && st.anims ? st.anims : (document.getAnimations ? document.getAnimations() : []);
		for (let i = 0; i < anims.length; i++) {
			try { anims[i].pause(); anims[i].currentTime = t; } catch {}
		}
		if (typeof window.__weftSetShaderTime === "function") {
			try { window.__weftSetShaderTime(t / 1000); } catch {}
		}
		void document.documentElement.offsetHeight;
		return true;
	})()`, tMs)
	return r.evaluate(ctx, expr, nil)
}

func (r *Renderer) refreshSegmentScrubber(ctx context.Context) error {
	expr := `(() => {
		const st = window.__weftVid;
		if (!st) return false;
		st.blobs = [];
		st.anims = document.getAnimations ? document.getAnimations() : [];
		return true;
	})()`
	return r.evaluate(ctx, expr, nil)
}

type webCodecsEncoderInfo struct {
	WebCodecsCodec string `json:"webCodecsCodec"`
	WebMCodec      videoutil.VideoCodec
}

func (r *Renderer) initWebCodecsEncoder(ctx context.Context, width, height, fps int, preferredCodec string) (webCodecsEncoderInfo, error) {
	bitrate := int(math.Max(1_200_000, math.Min(12_000_000, float64(width)*float64(height)*float64(fps)*0.16)))
	prefJSON, _ := json.Marshal(preferredCodec)
	expr := fmt.Sprintf(`(async () => {
		if (typeof VideoEncoder !== "function" || typeof VideoFrame !== "function") {
			return { supported: false };
		}
		const w = %d, h = %d, fps = %d, bitrate = %d;
		const preferred = %s;
		// Prefer VP8 realtime first for crisp, fast software encoding; fall back to VP9.
		const candidates = preferred ? [preferred] : ["vp8", "vp09.00.10.08"];
		let chosen = null;
		for (const codec of candidates) {
			try {
				const sup = await VideoEncoder.isConfigSupported({ codec, width: w, height: h, framerate: fps, bitrate, latencyMode: "realtime" });
				if (sup && sup.supported) { chosen = codec; break; }
			} catch {}
		}
		if (!chosen) return { supported: false };
		const canvas = typeof OffscreenCanvas === "function" ? new OffscreenCanvas(w, h) : Object.assign(document.createElement("canvas"), { width: w, height: h });
		const ctx = canvas.getContext("2d");
		const state = {
			canvas,
			ctx,
			w,
			h,
			chunks: [],
			blobs: [],
			anims: document.getAnimations ? document.getAnimations() : [],
			toBlob: (mime, b64) => {
				const bin = atob(b64);
				const u8 = new Uint8Array(bin.length);
				for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
				return new Blob([u8], { type: mime });
			},
			q: Promise.resolve(),
			err: null,
			enc: null,
		};
		const enc = new VideoEncoder({
			output: (chunk) => {
				const buf = new Uint8Array(chunk.byteLength);
				chunk.copyTo(buf);
				let bin = "";
				for (let i = 0; i < buf.length; i += 0x8000) {
					bin += String.fromCharCode.apply(null, buf.subarray(i, i + 0x8000));
				}
				state.chunks.push({ t: chunk.timestamp, k: chunk.type === "key", d: btoa(bin) });
			},
			error: (e) => { state.err = String(e && e.message ? e.message : e); },
		});
		enc.configure({ codec: chosen, width: w, height: h, framerate: fps, bitrate, latencyMode: "realtime" });
		state.enc = enc;
		window.__weftVid = state;
		return { supported: true, webCodecsCodec: chosen };
	})()`, width, height, fps, bitrate, string(prefJSON))

	var res struct {
		Supported      bool   `json:"supported"`
		WebCodecsCodec string `json:"webCodecsCodec"`
	}
	if err := r.evaluate(ctx, expr, &res); err != nil {
		return webCodecsEncoderInfo{}, err
	}
	if !res.Supported {
		return webCodecsEncoderInfo{}, ErrVideoUnsupported
	}
	webmCodec := videoutil.CodecVP8
	if strings.HasPrefix(res.WebCodecsCodec, "vp09") {
		webmCodec = videoutil.CodecVP9
	}
	return webCodecsEncoderInfo{
		WebCodecsCodec: res.WebCodecsCodec,
		WebMCodec:      webmCodec,
	}, nil
}

func (r *Renderer) queueAndScrubNext(ctx context.Context, imgBytes []byte, mime string, frameIdx int, timestampUs, durationUs int64, keyFrame, letterbox, cacheBlob bool, nextTMs *float64) error {
	b64JSON, _ := json.Marshal(base64.StdEncoding.EncodeToString(imgBytes))
	mimeJSON, _ := json.Marshal(mime)
	scrubJS := ""
	if nextTMs != nil {
		scrubJS = fmt.Sprintf(`
		const nt = %g;
		const anims = st.anims || (document.getAnimations ? document.getAnimations() : []);
		for (let i = 0; i < anims.length; i++) {
			try { anims[i].pause(); anims[i].currentTime = nt; } catch {}
		}
		if (typeof window.__weftSetShaderTime === "function") {
			try { window.__weftSetShaderTime(nt / 1000); } catch {}
		}
		void document.documentElement.offsetHeight;`, *nextTMs)
	}
	expr := fmt.Sprintf(`(() => {
		const st = window.__weftVid;
		if (!st) throw new Error("video encoder not initialized");
		if (st.err) throw new Error(st.err);
		const job = (async () => {
			const blob = st.toBlob(%s, %s);
			if (%t) st.blobs[%d] = blob;
			const bmp = await createImageBitmap(blob);
			const ctx = st.ctx;
			if (%t) {
				ctx.fillStyle = "#0b0e14";
				ctx.fillRect(0, 0, st.w, st.h);
				const s = Math.min(st.w / bmp.width, st.h / bmp.height);
				const dw = bmp.width * s, dh = bmp.height * s;
				ctx.drawImage(bmp, (st.w - dw) / 2, (st.h - dh) / 2, dw, dh);
			} else {
				ctx.clearRect(0, 0, st.w, st.h);
				ctx.drawImage(bmp, 0, 0, st.w, st.h);
			}
			bmp.close();
			const frame = new VideoFrame(st.canvas, { timestamp: %d, duration: %d });
			st.enc.encode(frame, { keyFrame: %t });
			frame.close();
		})();
		st.q = st.q.then(() => job);%s
		return true;
	})()`, string(mimeJSON), string(b64JSON), cacheBlob, frameIdx, letterbox, timestampUs, durationUs, keyFrame, scrubJS)
	return r.evaluate(ctx, expr, nil)
}

func (r *Renderer) encodeStaticSegment(ctx context.Context, imgBytes []byte, mime string, frameCount, fps, keyEvery, baseFrameIdx int, baseTimestampUs int64, letterbox bool) error {
	b64JSON, _ := json.Marshal(base64.StdEncoding.EncodeToString(imgBytes))
	mimeJSON, _ := json.Marshal(mime)
	expr := fmt.Sprintf(`(async () => {
		const st = window.__weftVid;
		if (!st) throw new Error("video encoder not initialized");
		const blob = st.toBlob(%s, %s);
		const bmp = await createImageBitmap(blob);
		const ctx = st.ctx;
		if (%t) {
			ctx.fillStyle = "#0b0e14";
			ctx.fillRect(0, 0, st.w, st.h);
			const s = Math.min(st.w / bmp.width, st.h / bmp.height);
			const dw = bmp.width * s, dh = bmp.height * s;
			ctx.drawImage(bmp, (st.w - dw) / 2, (st.h - dh) / 2, dw, dh);
		} else {
			ctx.clearRect(0, 0, st.w, st.h);
			ctx.drawImage(bmp, 0, 0, st.w, st.h);
		}
		bmp.close();
		const fps = %d;
		const frameDurUs = Math.floor(1000000 / fps);
		const keyEvery = %d;
		const baseIdx = %d;
		const baseTsUs = %d;
		const total = %d;
		for (let fi = 0; fi < total; fi++) {
			const tsUs = baseTsUs + Math.floor((fi * 1000000) / fps);
			const gIdx = baseIdx + fi;
			const frame = new VideoFrame(st.canvas, { timestamp: tsUs, duration: frameDurUs });
			st.enc.encode(frame, { keyFrame: gIdx === 0 || gIdx %% keyEvery === 0 });
			frame.close();
		}
		return true;
	})()`, string(mimeJSON), string(b64JSON), letterbox, fps, keyEvery, baseFrameIdx, baseTimestampUs, frameCount)
	return r.evaluate(ctx, expr, nil)
}

func (r *Renderer) encodeRepeatedCycles(ctx context.Context, cycleFrames, totalFrames, fps, keyEvery, baseFrameIdx int, baseTimestampUs int64, letterbox bool) error {
	expr := fmt.Sprintf(`(async () => {
		const st = window.__weftVid;
		if (!st) throw new Error("video encoder not initialized");
		await st.q;
		if (st.err) throw new Error(st.err);
		const ctx = st.ctx;
		const fps = %d;
		const frameDurUs = Math.floor(1000000 / fps);
		const keyEvery = %d;
		const cycleFrames = %d;
		const baseIdx = %d;
		const baseTsUs = %d;
		const total = %d;
		const letterbox = %t;
		for (let fi = cycleFrames; fi < total; fi++) {
			const blob = st.blobs[fi %% cycleFrames];
			if (!blob) continue;
			const bmp = await createImageBitmap(blob);
			if (letterbox) {
				ctx.fillStyle = "#0b0e14";
				ctx.fillRect(0, 0, st.w, st.h);
				const s = Math.min(st.w / bmp.width, st.h / bmp.height);
				const dw = bmp.width * s, dh = bmp.height * s;
				ctx.drawImage(bmp, (st.w - dw) / 2, (st.h - dh) / 2, dw, dh);
			} else {
				ctx.clearRect(0, 0, st.w, st.h);
				ctx.drawImage(bmp, 0, 0, st.w, st.h);
			}
			bmp.close();
			const tsUs = baseTsUs + Math.floor((fi * 1000000) / fps);
			const gIdx = baseIdx + fi;
			const frame = new VideoFrame(st.canvas, { timestamp: tsUs, duration: frameDurUs });
			st.enc.encode(frame, { keyFrame: gIdx === 0 || gIdx %% keyEvery === 0 });
			frame.close();
		}
		return true;
	})()`, fps, keyEvery, cycleFrames, baseFrameIdx, baseTimestampUs, totalFrames, letterbox)
	return r.evaluate(ctx, expr, nil)
}

func (r *Renderer) flushWebCodecsEncoder(ctx context.Context) ([]videoutil.Chunk, error) {
	expr := `(async () => {
		const st = window.__weftVid;
		if (!st) throw new Error("video encoder missing");
		await st.q;
		await st.enc.flush();
		if (st.err) throw new Error(st.err);
		st.blobs = [];
		try { st.enc.close(); } catch {}
		const out = st.chunks;
		window.__weftVid = null;
		return out;
	})()`
	var raw []struct {
		T int64  `json:"t"`
		K bool   `json:"k"`
		D string `json:"d"`
	}
	if err := r.evaluate(ctx, expr, &raw); err != nil {
		return nil, err
	}
	chunks := make([]videoutil.Chunk, len(raw))
	for i, item := range raw {
		data, err := base64.StdEncoding.DecodeString(item.D)
		if err != nil {
			return nil, err
		}
		chunks[i] = videoutil.Chunk{
			TimestampUs: item.T,
			Keyframe:    item.K,
			Data:        data,
		}
	}
	return chunks, nil
}

func (r *Renderer) renderViaFFmpeg(ctx context.Context, segments []measuredSegment, outW, outH, fps, totalFrames int, progress func(done, total int)) ([]byte, error) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, ErrVideoUnsupported
	}
	tmpDir, err := os.MkdirTemp("", "weft-video-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	outPath := filepath.Join(tmpDir, "out.webm")
	vf := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=#0b0e14", outW, outH, outW, outH)
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-y",
		"-f", "image2pipe",
		"-vcodec", "mjpeg",
		"-framerate", strconv.Itoa(fps),
		"-i", "-",
		"-vf", vf,
		"-c:v", "libvpx",
		"-deadline", "realtime",
		"-cpu-used", "8",
		"-row-mt", "1",
		"-threads", "0",
		"-b:v", "2M",
		"-auto-alt-ref", "0",
		outPath,
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	var errBuf strings.Builder
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	single := len(segments) == 1
	frameIdx := 0
	var writeErr error
	for segIdx, seg := range segments {
		if ctx.Err() != nil {
			writeErr = ctx.Err()
			break
		}
		if !single || segIdx > 0 {
			if err := r.load(ctx, seg.spec.ArtboardID, seg.spec.Width, seg.spec.Height, loadOpts{}); err != nil {
				writeErr = err
				break
			}
		}
		capScale := math.Min(float64(outW)/seg.clip.Width, float64(outH)/seg.clip.Height)
		if capScale <= 0 {
			capScale = 1
		}
		if seg.isStatic {
			imgBytes, _, err := r.captureVideoFrame(ctx, seg.clip, capScale)
			if err != nil {
				writeErr = err
				break
			}
			for fi := 0; fi < seg.frameCount; fi++ {
				if _, err := stdin.Write(imgBytes); err != nil {
					writeErr = err
					break
				}
			}
			if writeErr != nil {
				break
			}
			frameIdx += seg.frameCount
			if progress != nil {
				progress(frameIdx, totalFrames)
			}
			continue
		}

		uniqueFrames := seg.frameCount
		var loopBuf [][]byte
		if seg.cycleFrames > 0 {
			uniqueFrames = seg.cycleFrames
			loopBuf = make([][]byte, 0, uniqueFrames)
		}
		for fi := 0; fi < uniqueFrames; fi++ {
			if err := ctx.Err(); err != nil {
				writeErr = err
				break
			}
			tMs := float64(fi) * 1000.0 / float64(fps)
			if err := r.scrubFrameSync(ctx, tMs); err != nil {
				writeErr = err
				break
			}
			jpgBytes, _, err := r.captureVideoFrame(ctx, seg.clip, capScale)
			if err != nil {
				writeErr = err
				break
			}
			if loopBuf != nil {
				loopBuf = append(loopBuf, jpgBytes)
			}
			if _, err := stdin.Write(jpgBytes); err != nil {
				writeErr = err
				break
			}
			frameIdx++
			if progress != nil {
				progress(frameIdx, totalFrames)
			}
		}
		if writeErr != nil {
			break
		}
		if loopBuf != nil && seg.frameCount > uniqueFrames {
			for fi := uniqueFrames; fi < seg.frameCount; fi++ {
				if _, err := stdin.Write(loopBuf[fi%len(loopBuf)]); err != nil {
					writeErr = err
					break
				}
			}
			if writeErr != nil {
				break
			}
			frameIdx += seg.frameCount - uniqueFrames
			if progress != nil {
				progress(frameIdx, totalFrames)
			}
		}
	}
	_ = stdin.Close()
	if waitErr := cmd.Wait(); writeErr != nil {
		return nil, writeErr
	} else if waitErr != nil {
		return nil, fmt.Errorf("ffmpeg video export failed: %w (%s)", waitErr, strings.TrimSpace(errBuf.String()))
	}
	return os.ReadFile(outPath)
}

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	thumbSize   = 360
	maxThumbPix = 80_000_000 // これより大きい画像は展開するとメモリーを使いすぎる
)

// handleThumb は一覧用の小さなJPEGを返す。作ったものは data/thumbs に残して使い回す。
func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	n, err := s.fence.Resolve(r.URL.Query().Get("p"))
	if err != nil {
		fail(w, r, err)
		return
	}
	kind := kindOf(n.path)
	if n.info.IsDir() || kind != KImage && kind != KHTML && kind != KVideo {
		http.NotFound(w, r)
		return
	}
	if kind == KImage && (n.info.Size() < 24<<10 || extOf(n.path) == "svg") {
		rawHeaders(w)
		serveFile(w, r, n, inert)
		return
	}
	sum := sha256.Sum256([]byte(n.real + "\x00" + fileVersion(n.info)))
	cache := filepath.Join(s.data, "thumbs", hex.EncodeToString(sum[:16])+".jpg")
	if _, err := os.Stat(cache); err != nil {
		switch kind {
		case KHTML:
			err = s.shots.once(cache, func() error { return s.shoot(n, cache) })
		case KVideo:
			err = s.stills.once(cache, func() error { return still(r.Context(), n.real, cache) })
		default:
			s.thumbs <- struct{}{}
			err = makeThumb(n.real, cache)
			<-s.thumbs
		}
		if err != nil && kind != KImage {
			http.Error(w, errText(reqJa(r), err), http.StatusNotFound)
			return
		}
		if err != nil { // AVIF など、Go で読めない形式は元の画像をそのまま返す
			rawHeaders(w)
			serveFile(w, r, n, inert)
			return
		}
	}
	// URLに版(v)が入っているので、長く保存させてよい。
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, cache)
}

// still は、動画から1枚を取り出す。真っ黒な出だしを避けて、初めの2秒ほどから絵のある場面を選ぶ。
func still(ctx context.Context, src, dst string) error {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-threads", "2", "-i", "file:"+src, "-an", "-sn",
		"-vf", "scale='min(960,iw)':-2,thumbnail=50", "-frames:v", "1", "-f", "image2pipe", "-c:v", "png", "-")
	var pic, note bytes.Buffer
	cmd.Stdout, cmd.Stderr = &pic, &note
	if err := cmd.Run(); errors.Is(err, exec.ErrNotFound) {
		return errNoTool
	} else if err != nil {
		return fmt.Errorf(tr(cliJa(), "動画から絵を取り出せません: %w %s"), err, oneLine(note.String(), 200))
	}
	img, _, err := image.Decode(&pic)
	if err != nil {
		return err
	}
	return saveThumb(img, dst)
}

func makeThumb(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return err
	}
	if cfg.Width*cfg.Height > maxThumbPix {
		return image.ErrFormat
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	return saveThumb(img, dst)
}

func saveThumb(img image.Image, dst string) error {
	b := img.Bounds()
	scale := min(1, float64(thumbSize)/float64(min(b.Dx(), b.Dy())), 1200/float64(max(b.Dx(), b.Dy())))
	out := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{225, 229, 229, 255}), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(out, out.Bounds(), img, b, draw.Over, nil)

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := jpeg.Encode(tmp, out, &jpeg.Options{Quality: 78}); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

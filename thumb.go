package main

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"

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
		fail(w, err)
		return
	}
	page := kindOf(n.path) == KHTML
	if n.info.IsDir() || kindOf(n.path) != KImage && !page {
		http.NotFound(w, r)
		return
	}
	if !page && (n.info.Size() < 24<<10 || extOf(n.path) == "svg") {
		rawHeaders(w)
		serveFile(w, r, n, inert)
		return
	}
	sum := sha256.Sum256([]byte(n.real + "\x00" + fileVersion(n.info)))
	cache := filepath.Join(s.data, "thumbs", hex.EncodeToString(sum[:16])+".jpg")
	if _, err := os.Stat(cache); err != nil {
		if page {
			err = s.shots.once(cache, func() error { return s.shoot(n, cache) })
		} else {
			s.thumbs <- struct{}{}
			err = makeThumb(n.real, cache)
			<-s.thumbs
		}
		if err != nil && page {
			http.Error(w, err.Error(), http.StatusNotFound)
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

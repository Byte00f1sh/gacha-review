package bench

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"strconv"

	"github.com/disintegration/imaging"
)

const thumbMax = 512

var errSkipThumb = errors.New("skip thumb")

func (a *App) EnsureThumb(id int64) (string, error) {
	v, err, _ := a.sf.Do("thumb:"+strconv.FormatInt(id, 10), func() (any, error) {
		return a.ensureThumb(id)
	})
	if err != nil {
		return "", err
	}
	return v.(string), nil
}

func (a *App) ensureThumb(id int64) (string, error) {
	img, err := a.DB.GetImage(id)
	if err != nil {
		return "", err
	}
	if img.Missing {
		return "", ErrMissing
	}
	rel := thumbRel(id, img.Rev)
	failRel := thumbFailRel(id, img.Rev)
	if img.ThumbFor == img.Mtime && img.Mtime != 0 {
		if _, err := a.cache.Stat(rel); err == nil {
			return rel, nil
		}
	}
	if b, err := a.cache.Read(failRel); err == nil && string(b) == strconv.FormatInt(img.Mtime, 10) {
		return "", errSkipThumb
	}
	resolved, err := a.resolvePath(img)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if fi.Size() > 80<<20 {
		_ = a.cache.Write(failRel, []byte(strconv.FormatInt(img.Mtime, 10)))
		return "", errSkipThumb
	}
	if img.Width > 0 && img.Height > 0 && int64(img.Width)*int64(img.Height) > 40_000_000 {
		_ = a.cache.Write(failRel, []byte(strconv.FormatInt(img.Mtime, 10)))
		return "", errSkipThumb
	}
	decoded, err := imaging.Open(resolved, imaging.AutoOrientation(true))
	if err != nil {
		_ = a.cache.Write(failRel, []byte(strconv.FormatInt(img.Mtime, 10)))
		return "", err
	}
	fitted := imaging.Fit(decoded, thumbMax, thumbMax, imaging.Linear)
	b := fitted.Bounds()
	dst := checkerImage(b.Dx(), b.Dy())
	draw.Draw(dst, dst.Bounds(), fitted, b.Min, draw.Over)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return "", err
	}
	if err := a.cache.Write(rel, buf.Bytes()); err != nil {
		return "", err
	}
	_ = a.cache.Remove(failRel)
	ow, oh := decoded.Bounds().Dx(), decoded.Bounds().Dy()
	_ = a.DB.SetThumb(id, ow, oh, img.Mtime)
	return rel, nil
}

func safeRev(rev string) string {
	if len(rev) < 8 || len(rev) > 64 {
		return ""
	}
	for _, c := range rev {
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return ""
		}
	}
	return rev
}

func thumbRel(id int64, rev string) string {
	if rev = safeRev(rev); rev != "" {
		return fmt.Sprintf("thumbs/%d-%s.jpg", id, rev)
	}
	return fmt.Sprintf("thumbs/%d.jpg", id)
}

func thumbFailRel(id int64, rev string) string {
	if rev = safeRev(rev); rev != "" {
		return fmt.Sprintf("thumbs/%d-%s.fail", id, rev)
	}
	return fmt.Sprintf("thumbs/%d.fail", id)
}

func shareThumbRel(id int64, rev string) string {
	if rev = safeRev(rev); rev != "" {
		return fmt.Sprintf("share-thumbs/%d-%s.jpg", id, rev)
	}
	return fmt.Sprintf("share-thumbs/%d.jpg", id)
}

func (a *App) forgetThumb(id int64, rev string) {
	_ = a.cache.Remove(thumbRel(id, rev))
	_ = a.cache.Remove(thumbFailRel(id, rev))
	_ = a.cache.Remove(thumbRel(id, ""))
	_ = a.cache.Remove(thumbFailRel(id, ""))
}

func checkerImage(w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	a := color.NRGBA{R: 88, G: 80, B: 72, A: 255}
	b := color.NRGBA{R: 54, G: 49, B: 44, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if ((x/14)+(y/14))%2 == 0 {
				dst.SetNRGBA(x, y, a)
			} else {
				dst.SetNRGBA(x, y, b)
			}
		}
	}
	return dst
}

func (a *App) enqueueThumb(id int64) {
	select {
	case a.jobs <- id:
	default:
	}
}

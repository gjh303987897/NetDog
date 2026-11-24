package filemanager

import (
	"bytes"
	"context"
	"image/png"

	"github.com/gen2brain/h265/heic"

	"netdog/internal/applepreview"
)

const imagePreviewTooLarge = "Image is too large to preview (maximum 20 MiB and 24 megapixels)."

var heifDecodeSlot = make(chan struct{}, 1)

func (f *FS) heifPreview(ctx context.Context, p *Preview, size int64, format string) (*Preview, error) {
	if size > ImagePreviewLimit {
		p.Message = imagePreviewTooLarge
		return p, nil
	}
	data, truncated, err := f.readPreview(ctx, p.Path, ImagePreviewLimit, nil)
	if err != nil {
		return p, err
	}
	if truncated {
		p.Message = imagePreviewTooLarge
		return p, nil
	}
	return decodeHEIFPreview(ctx, p, data, format)
}

func decodeHEIFPreview(ctx context.Context, p *Preview, data []byte, format string) (*Preview, error) {
	select {
	case heifDecodeSlot <- struct{}{}:
		defer func() { <-heifDecodeSlot }()
	case <-ctx.Done():
		return p, ctx.Err()
	}
	if ctx.Err() != nil {
		return p, ctx.Err()
	}

	if decoder, err := applepreview.NewImageDecoder(); err == nil {
		thumbnail, err := decoder.DecodeHEIF(data, ImagePreviewPixels, imagePreviewDimension)
		_ = decoder.Close()
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		if thumbnail.TooLarge {
			p.Message = imagePreviewTooLarge
			return p, nil
		}
		if err == nil {
			if bitmap, err := png.Decode(bytes.NewReader(thumbnail.PNG)); err == nil {
				p.Kind, p.Image, p.Width, p.Height, p.Format = PreviewImage, bitmap, thumbnail.Width, thumbnail.Height, format
				return p, ctx.Err()
			}
		}
	}

	cfg, err := heic.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		p.Message = "This image could not be decoded."
		return p, nil
	}
	if !imagePreviewSizeOK(cfg.Width, cfg.Height) {
		p.Message = imagePreviewTooLarge
		return p, nil
	}
	bitmap, err := heic.Decode(bytes.NewReader(data), heic.Options{AutoRotate: true, FrameSizeLimit: ImagePreviewPixels, Threads: 1})
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	if err != nil {
		p.Message = "This image could not be decoded."
		return p, nil
	}
	w, h := bitmap.Bounds().Dx(), bitmap.Bounds().Dy()
	if !imagePreviewSizeOK(w, h) {
		p.Message = imagePreviewTooLarge
		return p, nil
	}
	p.Kind, p.Image, p.Width, p.Height, p.Format = PreviewImage, previewThumbnail(bitmap, w, h), w, h, format
	return p, ctx.Err()
}

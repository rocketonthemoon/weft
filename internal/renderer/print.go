package renderer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
)

// ErrPrintUnsupported is returned by PrintPDF when the page engine cannot print vector PDFs.
var ErrPrintUnsupported = errors.New("this renderer cannot print PDFs")

// PDFPrinter is a Page that can also print its document to a vector PDF, one sheet per CSS page, with
// backgrounds and with the sizes the page's @page rules give. Pages that do not implement it make PrintPDF
// return ErrPrintUnsupported.
type PDFPrinter interface {
	PrintPDF(ctx context.Context) ([]byte, error)
}

// framesReady waits for the document's fonts and those of its same-origin frames.
const framesReady = `Promise.all([document, ...[...document.querySelectorAll("iframe")].map((f) => f.contentDocument).filter(Boolean)]
	.map((d) => d.fonts ? d.fonts.ready : null)).then(() => true)`

// PrintPDF loads path (a server path such as "/print?ids=…") and prints it to PDF.
func (r *Renderer) PrintPDF(ctx context.Context, path string) ([]byte, error) {
	var out []byte
	err := r.run(ctx, func() error {
		r.stateMu.Lock()
		r.shown = nil // the page no longer shows an artboard the next screenshot could reuse
		r.stateMu.Unlock()

		pg := r.openPage()
		var printer PDFPrinter
		if pg != nil {
			p, ok := pg.(PDFPrinter)
			if !ok {
				return ErrPrintUnsupported
			}
			printer = p
		}
		if err := r.navigate(ctx, r.baseURL+path); err != nil {
			return err
		}
		if err := r.evaluate(ctx, framesReady, nil); err != nil {
			return err
		}
		if printer != nil {
			b, err := printer.PrintPDF(ctx)
			out = b
			return err
		}
		raw, err := r.send(ctx, "Page.printToPDF", map[string]any{
			"printBackground":   true,
			"preferCSSPageSize": true,
			"marginTop":         0,
			"marginBottom":      0,
			"marginLeft":        0,
			"marginRight":       0,
		})
		if err != nil {
			return err
		}
		var res struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return err
		}
		out, err = base64.StdEncoding.DecodeString(res.Data)
		return err
	})
	return out, err
}

package renderer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rocketonthemoon/weft/internal/pdfutil"
)

// ErrPrintUnsupported is returned by PrintPDF when the page engine cannot print vector PDFs.
var ErrPrintUnsupported = errors.New("this renderer cannot print PDFs")

// PDFPrinter is a Page that can also print its document to a vector PDF, one sheet per CSS page, with
// backgrounds and with the sizes the page's @page rules give. Pages that do not implement it make PrintPDF
// return ErrPrintUnsupported.
type PDFPrinter interface {
	PrintPDF(ctx context.Context) ([]byte, error)
}

// SheetPrinter is a Page whose engine prints every sheet at one size, ignoring @page sizes: PrintSheet prints the
// loaded document onto sheets of width×height CSS pixels, with backgrounds. PrintPDF prints each of its sheets to
// such a page on its own and merges the PDFs.
type SheetPrinter interface {
	PrintSheet(ctx context.Context, width, height float64) ([]byte, error)
}

// Sheet is one sheet of a printed document, for a SheetPrinter: Path, a server path showing only this sheet, and
// the sheet's size in CSS pixels.
type Sheet struct {
	Path          string
	Width, Height float64
}

// framesReady waits for the document's fonts and those of its same-origin frames.
const framesReady = `Promise.all([document, ...[...document.querySelectorAll("iframe")].map((f) => f.contentDocument).filter(Boolean)]
	.map((d) => d.fonts ? d.fonts.ready : null)).then(() => true)`

// PrintPDF loads path (a server path such as "/print?ids=…") and prints it to PDF. An engine that cannot size sheets
// from @page rules (a SheetPrinter) prints sheets instead, each on its own, into one PDF; when it fails to, PrintPDF
// returns an error wrapping ErrPrintUnsupported.
func (r *Renderer) PrintPDF(ctx context.Context, path string, sheets []Sheet) ([]byte, error) {
	return r.PrintPDFProgress(ctx, path, sheets, nil)
}

// PrintPDFProgress is PrintPDF with a callback reporting how many sheets have finished printing so far.
// SheetPrinter engines invoke onProgress after each sheet; PDFPrinter / Chrome CDP engines invoke it once
// with len(sheets) after the batch prints.
func (r *Renderer) PrintPDFProgress(ctx context.Context, path string, sheets []Sheet, onProgress func(done int)) ([]byte, error) {
	var out []byte
	err := r.run(ctx, func(ctx context.Context) error {
		r.stateMu.Lock()
		r.shown = nil // the page no longer shows an artboard the next screenshot could reuse
		r.stateMu.Unlock()

		pg := r.openPage()
		var printer PDFPrinter
		if pg != nil {
			p, ok := pg.(PDFPrinter)
			if !ok {
				sp, ok := pg.(SheetPrinter)
				if !ok || len(sheets) == 0 {
					return ErrPrintUnsupported
				}
				b, err := r.printSheets(ctx, sp, sheets, onProgress)
				if err != nil && ctx.Err() == nil && !isConnectionLost(err) {
					// The engine could not print (no PDF printer, a PDF the merge cannot read): say so, so the caller
					// can fall back to images.
					return fmt.Errorf("%w: %v", ErrPrintUnsupported, err)
				}
				out = b
				return err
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
			if err != nil {
				return err
			}
			out = b
			if onProgress != nil && len(sheets) > 0 {
				onProgress(len(sheets))
			}
			return nil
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
		if err == nil && onProgress != nil && len(sheets) > 0 {
			onProgress(len(sheets))
		}
		return err
	})
	return out, err
}

// printSheets prints each sheet on its own and merges them into one PDF. One document per sheet keeps each print
// cheap: an engine lays the whole document out again for every print.
func (r *Renderer) printSheets(ctx context.Context, sp SheetPrinter, sheets []Sheet, onProgress func(done int)) ([]byte, error) {
	pdfs := make([][]byte, 0, len(sheets))
	for i, sh := range sheets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := r.navigate(ctx, r.baseURL+sh.Path); err != nil {
			return nil, err
		}
		if err := r.evaluate(ctx, framesReady, nil); err != nil {
			return nil, err
		}
		b, err := sp.PrintSheet(ctx, sh.Width, sh.Height)
		if err != nil {
			return nil, err
		}
		pdfs = append(pdfs, b)
		if onProgress != nil {
			onProgress(i + 1)
		}
	}
	if len(pdfs) == 1 {
		return pdfs[0], nil
	}
	return pdfutil.Merge(pdfs)
}

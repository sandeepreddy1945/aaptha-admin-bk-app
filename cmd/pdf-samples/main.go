package main

import (
	"bytes"
	"fmt"
	stdimage "image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aaptha-admin-bk-app/internal/logging"
	"github.com/johnfercher/maroto/v2"
	"github.com/johnfercher/maroto/v2/pkg/components/col"
	marotoimage "github.com/johnfercher/maroto/v2/pkg/components/image"
	"github.com/johnfercher/maroto/v2/pkg/components/row"
	"github.com/johnfercher/maroto/v2/pkg/components/text"
	"github.com/johnfercher/maroto/v2/pkg/config"
	"github.com/johnfercher/maroto/v2/pkg/consts/align"
	"github.com/johnfercher/maroto/v2/pkg/consts/extension"
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/consts/pagesize"
	"github.com/johnfercher/maroto/v2/pkg/core"
	"github.com/johnfercher/maroto/v2/pkg/props"

	_ "golang.org/x/image/webp"
)

var (
	navy        = &props.Color{Red: 28, Green: 67, Blue: 78}
	teal        = &props.Color{Red: 13, Green: 136, Blue: 132}
	mint        = &props.Color{Red: 225, Green: 244, Blue: 240}
	paleBlue    = &props.Color{Red: 239, Green: 247, Blue: 248}
	coral       = &props.Color{Red: 222, Green: 113, Blue: 83}
	paleCoral   = &props.Color{Red: 255, Green: 238, Blue: 232}
	gold        = &props.Color{Red: 224, Green: 167, Blue: 62}
	ink         = &props.Color{Red: 48, Green: 61, Blue: 65}
	muted       = &props.Color{Red: 104, Green: 119, Blue: 121}
	white       = &props.Color{Red: 255, Green: 255, Blue: 255}
	lightBorder = &props.Color{Red: 220, Green: 231, Blue: 230}
)

type lineItem struct {
	name     string
	details  string
	quantity string
	unitRate int
}

func main() {
	if err := logging.Init(""); err != nil {
		log.New(os.Stderr, "", log.LstdFlags).Fatalf("initialize daily file logger: %v", err)
	}
	defer logging.Close()
	if err := os.MkdirAll(filepath.Join("samples", "pdf"), 0o755); err != nil {
		fatal(err)
	}
	logo, err := loadLogo(filepath.Join("logos", "aaptha.png"))
	if err != nil {
		fatal(fmt.Errorf("load Aaptha logo; run this command from the project root: %w", err))
	}
	if err := generateInvoice(filepath.Join("samples", "pdf", "invoice-sample.pdf"), logo); err != nil {
		fatal(err)
	}
	if err := generateQuotation(filepath.Join("samples", "pdf", "quotation-draft-sample.pdf"), logo); err != nil {
		fatal(err)
	}
	logging.Infof("Generated samples/pdf/invoice-sample.pdf")
	logging.Infof("Generated samples/pdf/quotation-draft-sample.pdf")
}

func loadLogo(path string) ([]byte, error) {
	original, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoded, _, err := stdimage.Decode(bytes.NewReader(original))
	if err != nil {
		return nil, fmt.Errorf("decode logo image: %w", err)
	}
	var normalized bytes.Buffer
	if err := png.Encode(&normalized, decoded); err != nil {
		return nil, fmt.Errorf("encode logo as PNG: %w", err)
	}
	return normalized.Bytes(), nil
}

func newDocument(title string) core.Maroto {
	cfg := config.NewBuilder().
		WithPageSize(pagesize.A4).
		WithLeftMargin(12).
		WithRightMargin(12).
		WithTopMargin(10).
		WithBottomMargin(12).
		WithAuthor("Aaptha Elder Care Services", true).
		WithCreator("Aaptha Elder Care Services sample PDF generator", true).
		WithTitle(title, true).
		Build()
	return maroto.New(cfg)
}

func textCell(span int, value string, size float64, color *props.Color, background *props.Color, alignment align.Type, style fontstyle.Type) core.Col {
	column := col.New(span)
	if background != nil {
		column = column.WithStyle(&props.Cell{BackgroundColor: background, BorderColor: background})
	}
	return column.Add(text.New(value, props.Text{
		Size:  size,
		Color: color,
		Align: alignment,
		Style: style,
		Left:  3,
		Right: 3,
		Top:   2,
	}))
}

func addBrandHeader(document core.Maroto, documentType string, accent *props.Color, logoBytes []byte) {
	logo := col.New(4).Add(marotoimage.NewFromBytes(logoBytes, extension.Type("png"), props.Rect{
		Center:             true,
		Percent:            96,
		JustReferenceWidth: true,
	}))
	document.AddRows(row.New(28).Add(
		logo,
		textCell(5, "Aaptha Elder Care Services", 12, navy, white, align.Left, fontstyle.Bold),
		textCell(3, documentType, 14, white, accent, align.Center, fontstyle.Bold),
	))
	document.AddRows(row.New(8).Add(
		textCell(4, "Bengaluru, Karnataka, India", 8, muted, paleBlue, align.Left, fontstyle.Normal),
		textCell(4, "Sample contact: +91 80 0000 0000", 8, muted, paleBlue, align.Center, fontstyle.Normal),
		textCell(4, "care@example.invalid", 8, muted, paleBlue, align.Right, fontstyle.Normal),
	))
	document.AddRows(row.New(2).Add(col.New(12).WithStyle(&props.Cell{BackgroundColor: accent})))
}

func addSection(document core.Maroto, title string) {
	document.AddRows(row.New(9).Add(
		textCell(12, strings.ToUpper(title), 9, teal, mint, align.Left, fontstyle.Bold),
	))
}

func addInfoRows(document core.Maroto, left, right []string) {
	lines := len(left)
	if len(right) > lines {
		lines = len(right)
	}
	for index := 0; index < lines; index++ {
		leftValue := ""
		rightValue := ""
		if index < len(left) {
			leftValue = left[index]
		}
		if index < len(right) {
			rightValue = right[index]
		}
		document.AddRows(row.New(8).Add(
			textCell(6, leftValue, 8, ink, paleBlue, align.Left, fontstyle.Normal),
			textCell(6, rightValue, 8, ink, paleBlue, align.Left, fontstyle.Normal),
		))
	}
}

func addItemsTable(document core.Maroto, items []lineItem) int {
	document.AddRows(row.New(9).Add(
		textCell(1, "#", 8, white, navy, align.Center, fontstyle.Bold),
		textCell(5, "Care service", 8, white, navy, align.Left, fontstyle.Bold),
		textCell(2, "Quantity", 8, white, navy, align.Center, fontstyle.Bold),
		textCell(2, "Rate", 8, white, navy, align.Right, fontstyle.Bold),
		textCell(2, "Amount", 8, white, navy, align.Right, fontstyle.Bold),
	))
	total := 0
	for index, item := range items {
		amount := item.unitRate * quantityCount(item.quantity)
		total += amount
		background := white
		if index%2 == 1 {
			background = paleBlue
		}
		document.AddRows(row.New(17).Add(
			textCell(1, strconv.Itoa(index+1), 8, muted, background, align.Center, fontstyle.Normal),
			textCell(5, item.name+" — "+item.details, 8, ink, background, align.Left, fontstyle.Normal),
			textCell(2, item.quantity, 8, ink, background, align.Center, fontstyle.Normal),
			textCell(2, money(item.unitRate), 8, ink, background, align.Right, fontstyle.Normal),
			textCell(2, money(amount), 8, ink, background, align.Right, fontstyle.Bold),
		))
	}
	document.AddRows(row.New(1).Add(col.New(12).WithStyle(&props.Cell{BackgroundColor: lightBorder})))
	return total
}

func addSummaryLine(document core.Maroto, label, amount string, highlight bool) {
	background := white
	labelColor := muted
	amountColor := ink
	style := fontstyle.Normal
	if highlight {
		background = mint
		labelColor = navy
		amountColor = teal
		style = fontstyle.Bold
	}
	document.AddRows(row.New(9).Add(
		textCell(9, label, 9, labelColor, background, align.Right, style),
		textCell(3, amount, 9, amountColor, background, align.Right, style),
	))
}

func generateInvoice(output string, logoBytes []byte) error {
	document := newDocument("Sample invoice — Aaptha Elder Care Services")
	addBrandHeader(document, "INVOICE", teal, logoBytes)
	document.AddRows(row.New(9).Add(
		textCell(12, "SAMPLE ONLY • NOT A TAX INVOICE", 8, coral, paleCoral, align.Center, fontstyle.Bold),
	))
	document.AddRows(row.New(12).Add(
		textCell(4, "Invoice No: AEC-INV-SAMPLE-001", 8, ink, white, align.Left, fontstyle.Bold),
		textCell(4, "Issue date: 29 Nov 2026", 8, ink, white, align.Left, fontstyle.Normal),
		textCell(4, "Payment due: 13 Dec 2026", 8, ink, white, align.Left, fontstyle.Normal),
	))
	addSection(document, "Bill to and service period")
	addInfoRows(document,
		[]string{
			"Sample client: Anita Rao",
			"12 Sample Street, Bengaluru, Karnataka 560001",
			"Client contact: +91 98 0000 0000",
		},
		[]string{
			"Care period: 01–30 Nov 2026",
			"Plan: Home care support",
			"Reference: AEC-CARE-SAMPLE-01",
		},
	)
	addSection(document, "Itemized services")
	items := []lineItem{
		{name: "Personal care visits", details: "Daily living and comfort support", quantity: "12 hours", unitRate: 850},
		{name: "Nursing support", details: "Scheduled wellness check sessions", quantity: "4 sessions", unitRate: 1200},
		{name: "Care coordination", details: "Monthly care planning and follow-up", quantity: "1 month", unitRate: 2000},
	}
	subtotal := addItemsTable(document, items)
	discount := 500
	amountDue := subtotal - discount
	addSummaryLine(document, "Subtotal", money(subtotal), false)
	addSummaryLine(document, "Sample service discount", "-"+money(discount), false)
	addSummaryLine(document, "Applicable taxes", "Not calculated", false)
	addSummaryLine(document, "Amount due before applicable taxes", money(amountDue), true)
	addSection(document, "Payment and terms")
	document.AddRows(row.New(18).Add(
		textCell(12, "Payment terms: due within 14 calendar days. Please include the invoice number in your payment reference. Payment instructions will be shared securely by Aaptha. Tax treatment and any applicable taxes must be confirmed before issuing an official invoice.", 8, ink, paleBlue, align.Left, fontstyle.Normal),
	))
	document.AddRows(row.New(9).Add(
		textCell(7, "Thank you for trusting Aaptha with your family's care.", 9, teal, white, align.Left, fontstyle.Bold),
		textCell(5, "Aaptha", 12, navy, white, align.Center, fontstyle.Italic),
	))
	document.AddRows(row.New(8).Add(
		textCell(7, "", 8, ink, white, align.Left, fontstyle.Normal),
		textCell(5, "For Aaptha Elder Care Services", 8, muted, white, align.Center, fontstyle.Normal),
	))
	document.AddRows(row.New(8).Add(
		textCell(7, "", 8, ink, white, align.Left, fontstyle.Normal),
		textCell(5, "Authorized signatory • sample", 7, muted, white, align.Center, fontstyle.Normal),
	))
	addFooter(document, "SAMPLE DOCUMENT • Verify organization, tax, client, service and payment details before issuing.")
	return savePDF(document, output)
}

func generateQuotation(output string, logoBytes []byte) error {
	document := newDocument("Draft quotation — Aaptha Elder Care Services")
	addBrandHeader(document, "QUOTATION", coral, logoBytes)
	document.AddRows(row.New(18).Add(
		textCell(12, "D R A F T", 28, paleCoral, white, align.Center, fontstyle.BoldItalic),
	))
	document.AddRows(row.New(11).Add(
		textCell(4, "Quote No: AEC-QUO-SAMPLE-001", 8, ink, white, align.Left, fontstyle.Bold),
		textCell(4, "Prepared: 29 Nov 2026", 8, ink, white, align.Left, fontstyle.Normal),
		textCell(4, "Valid through: 15 Dec 2026", 8, ink, white, align.Left, fontstyle.Normal),
	))
	addSection(document, "Prepared for")
	addInfoRows(document,
		[]string{
			"Sample client: Anita Rao",
			"12 Sample Street, Bengaluru, Karnataka 560001",
			"Client contact: +91 98 0000 0000",
		},
		[]string{
			"Proposed start: 01 Dec 2026",
			"Estimated care period: 1 month",
			"Assessment: Final plan subject to care assessment",
		},
	)
	addSection(document, "Proposed care plan and estimated pricing")
	items := []lineItem{
		{name: "Personal care visits", details: "Daily living and comfort support", quantity: "12 hours", unitRate: 850},
		{name: "Nursing support", details: "Scheduled wellness check sessions", quantity: "4 sessions", unitRate: 1200},
		{name: "Care coordination", details: "Monthly care planning and follow-up", quantity: "1 month", unitRate: 2000},
	}
	estimatedTotal := addItemsTable(document, items)
	addSummaryLine(document, "Estimated subtotal", money(estimatedTotal), false)
	addSummaryLine(document, "Estimated total before applicable taxes", money(estimatedTotal), true)
	addSection(document, "Quotation notes")
	document.AddRows(row.New(28).Add(
		textCell(12, "This quotation is a draft estimate, not an invoice or service agreement. Final pricing may change after assessment, confirmation of care hours and service scope, travel requirements, availability, or applicable taxes. Services begin only after the final care plan and terms are approved by both parties. This quotation is valid through 15 Dec 2026.", 8, ink, paleBlue, align.Left, fontstyle.Normal),
	))
	document.AddRows(row.New(9).Add(
		textCell(6, "Prepared by", 8, navy, white, align.Left, fontstyle.Bold),
		textCell(6, "Client acceptance", 8, ink, white, align.Left, fontstyle.Bold),
	))
	document.AddRows(row.New(8).Add(
		textCell(6, "Aaptha Elder Care Services", 8, navy, white, align.Left, fontstyle.Normal),
		textCell(6, "Name: __________________________", 8, ink, white, align.Left, fontstyle.Normal),
	))
	document.AddRows(row.New(8).Add(
		textCell(6, "Aaptha • Authorized representative", 8, navy, white, align.Left, fontstyle.Italic),
		textCell(6, "Signature: __________________  Date: __________", 8, ink, white, align.Left, fontstyle.Normal),
	))
	document.AddRows(row.New(12).Add(
		textCell(12, "QUOTATION ONLY — NOT AN INVOICE. Prices are estimates and may change after assessment; taxes and travel are not included unless confirmed in the final agreement.", 8, white, coral, align.Center, fontstyle.Bold),
	))
	addFooter(document, "DRAFT • For discussion only • No services or prices are confirmed until written acceptance.")
	return savePDF(document, output)
}

func addFooter(document core.Maroto, content string) {
	document.AddRows(row.New(11).Add(
		textCell(12, content, 7, muted, white, align.Center, fontstyle.Normal),
	))
}

func savePDF(document core.Maroto, output string) error {
	pdf, err := document.Generate()
	if err != nil {
		return fmt.Errorf("generate %s: %w", output, err)
	}
	if err := pdf.Save(output); err != nil {
		return fmt.Errorf("save %s: %w", output, err)
	}
	return nil
}

func quantityCount(quantity string) int {
	fields := strings.Fields(quantity)
	if len(fields) == 0 {
		return 0
	}
	count, _ := strconv.Atoi(fields[0])
	return count
}

func money(value int) string {
	return "INR " + commaNumber(value)
}

func commaNumber(value int) string {
	digits := strconv.Itoa(value)
	if len(digits) <= 3 {
		return digits
	}
	var groups []string
	for len(digits) > 3 {
		groups = append([]string{digits[len(digits)-3:]}, groups...)
		digits = digits[:len(digits)-3]
	}
	groups = append([]string{digits}, groups...)
	return strings.Join(groups, ",")
}

func fatal(err error) {
	logging.Errorf("%v", err)
	_ = logging.Close()
	os.Exit(1)
}

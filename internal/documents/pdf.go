package documents

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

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

	brandlogos "github.com/aaptha-admin-bk-app/logos"
)

var (
	navy        = &props.Color{Red: 28, Green: 67, Blue: 78}
	teal        = &props.Color{Red: 13, Green: 136, Blue: 132}
	mint        = &props.Color{Red: 225, Green: 244, Blue: 240}
	paleBlue    = &props.Color{Red: 239, Green: 247, Blue: 248}
	coral       = &props.Color{Red: 222, Green: 113, Blue: 83}
	paleCoral   = &props.Color{Red: 255, Green: 238, Blue: 232}
	ink         = &props.Color{Red: 48, Green: 61, Blue: 65}
	muted       = &props.Color{Red: 104, Green: 119, Blue: 121}
	white       = &props.Color{Red: 255, Green: 255, Blue: 255}
	lightBorder = &props.Color{Red: 220, Green: 231, Blue: 230}
)

type LineItem struct {
	Description     string
	Details         string
	Quantity        int64
	Unit            string
	UnitAmountPaise int64
}

type Invoice struct {
	Number        string
	ClientName    string
	ClientAddress string
	ClientPhone   string
	IssueDate     time.Time
	DueDate       time.Time
	ServicePeriod string
	Plan          string
	Reference     string
	Items         []LineItem
	SubtotalPaise int64
	DiscountPaise int64
	Notes         string
	PaymentTerms  string
}

type Quotation struct {
	Number        string
	ClientName    string
	ClientAddress string
	ClientPhone   string
	PreparedDate  time.Time
	ValidThrough  time.Time
	ProposedStart string
	EstimatedTerm string
	Assessment    string
	Items         []LineItem
	SubtotalPaise int64
	DiscountPaise int64
	Notes         string
}

func GenerateInvoicePDF(invoice Invoice) ([]byte, error) {
	document := newDocument("Invoice " + invoice.Number)
	addBrandHeader(document, "INVOICE", teal)
	document.AddRows(row.New(11).Add(
		textCell(4, "Invoice No: "+invoice.Number, 8, ink, white, align.Left, fontstyle.Bold),
		textCell(4, "Issue date: "+formatDate(invoice.IssueDate), 8, ink, white, align.Center, fontstyle.Normal),
		textCell(4, "Payment due: "+formatDate(invoice.DueDate), 8, ink, white, align.Right, fontstyle.Normal),
	))
	addSection(document, "Bill to and service period")
	addInfoRows(document,
		[]string{"Client: " + invoice.ClientName, "Address: " + valueOr(invoice.ClientAddress, "Not provided"), "Contact: " + valueOr(invoice.ClientPhone, "Not provided")},
		[]string{"Service period: " + valueOr(invoice.ServicePeriod, "Not specified"), "Care plan: " + valueOr(invoice.Plan, "Not specified"), "Reference: " + valueOr(invoice.Reference, "—")},
	)
	addSection(document, "Itemized services")
	addItemsTable(document, invoice.Items)
	addSummaryLine(document, "Subtotal", formatINR(invoice.SubtotalPaise), false)
	if invoice.DiscountPaise > 0 {
		addSummaryLine(document, "Discount", "-"+formatINR(invoice.DiscountPaise), false)
	}
	addSummaryLine(document, "Taxes", "Not included", false)
	addSummaryLine(document, "Amount due before applicable taxes", formatINR(invoice.SubtotalPaise-invoice.DiscountPaise), true)
	addSection(document, "Payment and notes")
	addInfoRows(document,
		[]string{"Payment terms: " + valueOr(invoice.PaymentTerms, "Due within 14 calendar days")},
		[]string{"Please include invoice number " + invoice.Number + " with payment."},
	)
	if invoice.Notes != "" {
		document.AddRows(row.New(16).Add(textCell(12, invoice.Notes, 8, ink, paleBlue, align.Left, fontstyle.Normal)))
	}
	document.AddRows(row.New(9).Add(
		textCell(12, "Tax treatment and applicable taxes must be confirmed before issuing an official tax invoice.", 7, muted, white, align.Center, fontstyle.Normal),
	))
	addFooter(document, "Aaptha Elder Care Services • Please contact Aaptha for payment instructions.")
	return renderPDF(document)
}

func GenerateQuotationPDF(quotation Quotation) ([]byte, error) {
	document := newDocument("Quotation " + quotation.Number)
	addBrandHeader(document, "QUOTATION", coral)
	document.AddRows(row.New(11).Add(
		textCell(4, "Quote No: "+quotation.Number, 8, ink, white, align.Left, fontstyle.Bold),
		textCell(4, "Prepared: "+formatDate(quotation.PreparedDate), 8, ink, white, align.Center, fontstyle.Normal),
		textCell(4, "Valid through: "+formatDate(quotation.ValidThrough), 8, ink, white, align.Right, fontstyle.Normal),
	))
	document.AddRows(row.New(13).Add(
		textCell(12, "D R A F T  •  ESTIMATE ONLY", 15, coral, paleCoral, align.Center, fontstyle.BoldItalic),
	))
	addSection(document, "Prepared for")
	addInfoRows(document,
		[]string{"Client: " + quotation.ClientName, "Address: " + valueOr(quotation.ClientAddress, "Not provided"), "Contact: " + valueOr(quotation.ClientPhone, "Not provided")},
		[]string{"Proposed start: " + valueOr(quotation.ProposedStart, "To be confirmed"), "Estimated term: " + valueOr(quotation.EstimatedTerm, "To be confirmed"), "Assessment: " + valueOr(quotation.Assessment, "Subject to care assessment")},
	)
	addSection(document, "Proposed care plan and estimated pricing")
	addItemsTable(document, quotation.Items)
	addSummaryLine(document, "Estimated subtotal", formatINR(quotation.SubtotalPaise), false)
	if quotation.DiscountPaise > 0 {
		addSummaryLine(document, "Estimated discount", "-"+formatINR(quotation.DiscountPaise), false)
	}
	addSummaryLine(document, "Estimated total before applicable taxes", formatINR(quotation.SubtotalPaise-quotation.DiscountPaise), true)
	addSection(document, "Quotation notes")
	notes := "This quotation is an estimate, not an invoice or service agreement. Final pricing may change after assessment, confirmation of care hours and service scope, travel requirements, availability, or applicable taxes. Services begin only after the final care plan and terms are approved by both parties."
	if quotation.Notes != "" {
		notes += " " + quotation.Notes
	}
	document.AddRows(row.New(24).Add(textCell(12, notes, 8, ink, paleBlue, align.Left, fontstyle.Normal)))
	document.AddRows(row.New(11).Add(
		textCell(12, "QUOTATION ONLY — NOT AN INVOICE. Prices are estimates; taxes and travel are excluded unless confirmed in the final agreement.", 8, white, coral, align.Center, fontstyle.Bold),
	))
	addFooter(document, "DRAFT • For discussion only • No services or prices are confirmed until written acceptance.")
	return renderPDF(document)
}

func newDocument(title string) core.Maroto {
	cfg := config.NewBuilder().
		WithPageSize(pagesize.A4).
		WithLeftMargin(12).
		WithRightMargin(12).
		WithTopMargin(10).
		WithBottomMargin(12).
		WithAuthor("Aaptha Elder Care Services", true).
		WithCreator("Aaptha Elder Care Services", true).
		WithTitle(title, true).
		Build()
	return maroto.New(cfg)
}

func addBrandHeader(document core.Maroto, documentType string, accent *props.Color) {
	logo := col.New(3).Add(marotoimage.NewFromBytes(brandlogos.AapthaPNG, extension.Type("png"), props.Rect{
		Center: true, Percent: 90, JustReferenceWidth: true,
	}))
	document.AddRows(row.New(25).Add(
		logo,
		textCell(6, "Aaptha Elder Care Services", 12, navy, white, align.Left, fontstyle.Bold),
		textCell(3, documentType, 13, white, accent, align.Center, fontstyle.Bold),
	))
	document.AddRows(row.New(8).Add(
		textCell(6, "Bengaluru, Karnataka, India", 8, muted, paleBlue, align.Left, fontstyle.Normal),
		textCell(6, "Aaptha Elder Care Services", 8, muted, paleBlue, align.Right, fontstyle.Normal),
	))
	document.AddRows(row.New(2).Add(col.New(12).WithStyle(&props.Cell{BackgroundColor: accent})))
}

func addSection(document core.Maroto, title string) {
	document.AddRows(row.New(9).Add(textCell(12, strings.ToUpper(title), 9, teal, mint, align.Left, fontstyle.Bold)))
}

func addInfoRows(document core.Maroto, left, right []string) {
	lines := len(left)
	if len(right) > lines {
		lines = len(right)
	}
	for index := 0; index < lines; index++ {
		leftValue, rightValue := "", ""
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

func addItemsTable(document core.Maroto, items []LineItem) {
	document.AddRows(row.New(9).Add(
		textCell(1, "#", 8, white, navy, align.Center, fontstyle.Bold),
		textCell(5, "Care service", 8, white, navy, align.Left, fontstyle.Bold),
		textCell(2, "Quantity", 8, white, navy, align.Center, fontstyle.Bold),
		textCell(2, "Rate", 8, white, navy, align.Right, fontstyle.Bold),
		textCell(2, "Amount", 8, white, navy, align.Right, fontstyle.Bold),
	))
	for index, item := range items {
		background := white
		if index%2 == 1 {
			background = paleBlue
		}
		description := item.Description
		if item.Details != "" {
			description += " — " + item.Details
		}
		quantity := strconv.FormatInt(item.Quantity, 10)
		if item.Unit != "" {
			quantity += " " + item.Unit
		}
		amount := item.Quantity * item.UnitAmountPaise
		document.AddRows(row.New(16).Add(
			textCell(1, strconv.Itoa(index+1), 8, muted, background, align.Center, fontstyle.Normal),
			textCell(5, description, 8, ink, background, align.Left, fontstyle.Normal),
			textCell(2, quantity, 8, ink, background, align.Center, fontstyle.Normal),
			textCell(2, formatINR(item.UnitAmountPaise), 8, ink, background, align.Right, fontstyle.Normal),
			textCell(2, formatINR(amount), 8, ink, background, align.Right, fontstyle.Bold),
		))
	}
	document.AddRows(row.New(1).Add(col.New(12).WithStyle(&props.Cell{BackgroundColor: lightBorder})))
}

func addSummaryLine(document core.Maroto, label, amount string, highlight bool) {
	background, labelColor, amountColor, style := white, muted, ink, fontstyle.Normal
	if highlight {
		background, labelColor, amountColor, style = mint, navy, teal, fontstyle.Bold
	}
	document.AddRows(row.New(9).Add(
		textCell(9, label, 9, labelColor, background, align.Right, style),
		textCell(3, amount, 9, amountColor, background, align.Right, style),
	))
}

func textCell(span int, value string, size float64, color, background *props.Color, alignment align.Type, style fontstyle.Type) core.Col {
	column := col.New(span)
	if background != nil {
		column = column.WithStyle(&props.Cell{BackgroundColor: background, BorderColor: background})
	}
	return column.Add(text.New(value, props.Text{
		Size: size, Color: color, Align: alignment, Style: style, Left: 3, Right: 3, Top: 2,
	}))
}

func addFooter(document core.Maroto, content string) {
	document.AddRows(row.New(11).Add(textCell(12, content, 7, muted, white, align.Center, fontstyle.Normal)))
}

func renderPDF(document core.Maroto) ([]byte, error) {
	pdf, err := document.Generate()
	if err != nil {
		return nil, fmt.Errorf("generate PDF: %w", err)
	}
	temporaryFile, err := os.CreateTemp("", "aaptha-document-*.pdf")
	if err != nil {
		return nil, fmt.Errorf("create temporary PDF: %w", err)
	}
	filename := temporaryFile.Name()
	if err := temporaryFile.Close(); err != nil {
		_ = os.Remove(filename)
		return nil, fmt.Errorf("close temporary PDF: %w", err)
	}
	defer os.Remove(filename)
	if err := pdf.Save(filename); err != nil {
		return nil, fmt.Errorf("save generated PDF: %w", err)
	}
	content, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("read generated PDF: %w", err)
	}
	return content, nil
}

func formatDate(value time.Time) string {
	return value.Format("02 Jan 2006")
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func formatINR(paise int64) string {
	negative := paise < 0
	if negative {
		paise = -paise
	}
	whole := paise / 100
	fraction := paise % 100
	digits := strconv.FormatInt(whole, 10)
	for index := len(digits) - 3; index > 0; index -= 3 {
		digits = digits[:index] + "," + digits[index:]
	}
	formatted := fmt.Sprintf("INR %s.%02d", digits, fraction)
	if negative {
		return "-" + formatted
	}
	return formatted
}

package api

import (
	"context"
	"net/url"
)

// CalendarEvent is a financial calendar event for a company (earnings report,
// earnings call, dividend, AGM, M&A milestone, etc.).
type CalendarEvent struct {
	ID                   string            `json:"id"`
	Title                string            `json:"title"`
	Description          string            `json:"description,omitempty"`
	EventType            string            `json:"event_type"`
	Status               string            `json:"status"`
	DatePrecision        string            `json:"date_precision"`
	FiscalPeriod         string            `json:"fiscal_period,omitempty"`
	ScheduledAt          string            `json:"scheduled_at"`
	Timezone             string            `json:"timezone"`
	LocalTime            string            `json:"local_time"`
	ScheduledAtChangedAt string            `json:"scheduled_at_changed_at,omitempty"`
	SourceArticleID      string            `json:"source_article_id,omitempty"`
	Source               *CalendarSource   `json:"source,omitempty"`
	CompanyID            string            `json:"company_id"`
	Company              *CalendarCompany  `json:"company,omitempty"`
	Country              string            `json:"country"`
	Dividend             *Dividend         `json:"dividend"`
	ProposedDividend     *ProposedDividend `json:"proposed_dividend"`
	CoverageEvent        *CoverageEvent    `json:"coverage_event,omitempty"`
	UpdatedAt            string            `json:"updated_at,omitempty"`
}

// CalendarSource is who published the event's current date: an article's
// source or the company's own website. It is nil when our editors set the date.
// ArticleID is empty when the article is not retrievable.
type CalendarSource struct {
	Type      string `json:"type"`
	Name      string `json:"name,omitempty"`
	URL       string `json:"url,omitempty"`
	ArticleID string `json:"article_id,omitempty"`
}

// CoverageEvent is the news event that covered a calendar date once it arrived.
type CoverageEvent struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Significance string `json:"significance,omitempty"`
	URL          string `json:"url,omitempty"`
}

// CalendarCompany is the issuer inlined on a calendar event row, returned by
// default. ID is the same value as the event's CompanyID; Ticker is the issuer's
// primary active listing and is empty for an unlisted issuer. It is nil when the
// issuer is withheld, or when a narrowing fields= selection omits "company".
type CalendarCompany struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Ticker string `json:"ticker"`
}

// Dividend holds the dates and amounts of a dividend calendar event. It is null
// for non-dividend events. ExDate is only ever a stated date; CalculatedExDate
// is worked out from the record date. Amounts, AmountsVary and Proposed have no
// omitempty so JSON output keeps the API's [] and false.
type Dividend struct {
	ExDate           string           `json:"ex_date,omitempty"`
	RecordDate       string           `json:"record_date,omitempty"`
	PaymentDate      string           `json:"payment_date,omitempty"`
	DeclarationDate  string           `json:"declaration_date,omitempty"`
	Kind             string           `json:"kind,omitempty"`
	CalculatedExDate string           `json:"calculated_ex_date,omitempty"`
	Amounts          []DividendAmount `json:"amounts"`
	AmountsVary      bool             `json:"amounts_vary"`
	AmountBasis      string           `json:"amount_basis,omitempty"`
	Proposed         bool             `json:"proposed"`
}

// ProposedDividend is the cash dividend a board proposes to its AGM, so only an
// AGM has one. Nil means we hold no proposal, not that none was made.
// EstimatedExDate is our estimate if the meeting approves it, and is empty when
// the release states its own ex-date.
type ProposedDividend struct {
	Amounts         []DividendAmount `json:"amounts"`
	EstimatedExDate string           `json:"estimated_ex_date,omitempty"`
}

// DividendAmount is the dividend on one share class, as a decimal string in
// main currency units per share. PaidAmount is the same payment in another
// currency, not an extra one.
type DividendAmount struct {
	ShareClass          string `json:"share_class,omitempty"`
	Amount              string `json:"amount,omitempty"`
	Currency            string `json:"currency,omitempty"`
	CapitalReturnAmount string `json:"capital_return_amount,omitempty"`
	PaidAmount          string `json:"paid_amount,omitempty"`
	PaidCurrency        string `json:"paid_currency,omitempty"`
}

func (c *Client) ListCalendarEvents(ctx context.Context, params url.Values) ([]CalendarEvent, *Pagination, *Response, error) {
	return ListPage[CalendarEvent](ctx, c, "/calendar_events", params, "calendar_events")
}

func (c *Client) ListAllCalendarEvents(ctx context.Context, params url.Values) ([]CalendarEvent, *Response, error) {
	return ListAll[CalendarEvent](ctx, c, "/calendar_events", params, "calendar_events")
}

func (c *Client) GetCalendarEvent(ctx context.Context, id string) (*CalendarEvent, *Response, error) {
	var wrapper struct {
		CalendarEvent CalendarEvent `json:"calendar_event"`
	}
	resp, err := c.Get(ctx, "/calendar_events/"+url.PathEscape(id), nil, &wrapper)
	if err != nil {
		return nil, resp, err
	}
	return &wrapper.CalendarEvent, resp, nil
}

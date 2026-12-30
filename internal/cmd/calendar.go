package cmd

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/nordic-financial-news/nfn-cli/internal/api"
	"github.com/nordic-financial-news/nfn-cli/internal/output"
	"github.com/spf13/cobra"
)

var calendarCmd = &cobra.Command{
	Use:   "calendar",
	Short: "Browse calendar events",
}

var calendarListCmd = &cobra.Command{
	Use:   "list",
	Short: "List calendar events",
	Long: `List scheduled corporate dates: earnings reports, AGMs, dividends and the like.

Only dates from today onward are listed unless --scheduled-after,
--scheduled-before or --updated-after is given, so a past report or dividend
needs a window that includes it. Times are shown in each issuer's local time,
and a date with no announced time shows none.

A dividend's date is its ex-date, else its record date, else its payment
date, and the window filters on that. To find dividends paid or going ex in a
period, add --dividend-by payment or --dividend-by ex: the window then filters
on that date, and both ends are required as bare dates. It returns dividend
events only, in date order, and leaves out dividends without that date, so an
empty result does not mean nothing is paid.

An AGM can carry the dividend its board proposes, for Danish companies
listed in Copenhagen. Use --event-type dividend,agm to include proposals, and
count payments from dividend events only: one can have both.`,
	Example: `  nfn calendar list --limit 10
  nfn calendar list --ticker VOLV-B
  nfn calendar list --ticker VOLV-B --scheduled-after 2026-01-01
  nfn calendar list --company uejazctgchj4
  nfn calendar list --event-type earnings_report,dividend
  nfn calendar list --country SE,NO --scheduled-before 2026-12-31
  nfn calendar list --scheduled-after 2026-10-01 --scheduled-before 2026-10-31
  nfn calendar list --market SE --event-type earnings_report
  nfn calendar list --market DK --event-type dividend,agm
  nfn calendar list --dividend-by payment --scheduled-after 2027-01-01 --scheduled-before 2027-01-31 --market SE
  nfn calendar list --domicile FI
  nfn calendar list --exchange XSTO,XCSE
  nfn calendar list --watchlist-id a1b2c3d4e5f6
  nfn calendar list --all --format json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := apiClientFromContext(cmd)
		f := formatterFromContext(cmd)

		if err := validateDividendBy(cmd); err != nil {
			return err
		}
		params := buildCalendarParams(cmd)
		dividendBy := params.Get("dividend_by")
		if f.Format() != "json" {
			withWhenFields(params)
		}
		watchlistID, _ := cmd.Flags().GetString("watchlist-id")

		all, _ := cmd.Flags().GetBool("all")
		if all {
			events, resp, err := client.ListAllCalendarEvents(cmd.Context(), params)
			if err != nil {
				return watchlistFilterError(err, watchlistID)
			}
			return renderCalendarEvents(f, events, nil, planLimitedFrom(resp), calendarWindowed(params), dividendBy)
		}

		events, pagination, resp, err := client.ListCalendarEvents(cmd.Context(), params)
		if err != nil {
			return watchlistFilterError(err, watchlistID)
		}
		return renderCalendarEvents(f, events, pagination, planLimitedFrom(resp), calendarWindowed(params), dividendBy)
	},
}

var calendarGetCmd = &cobra.Command{
	Use:   "get <id>",
	Short: "Get calendar event details",
	Long: `Get one calendar event: its date, issuer, who published the date and the
news event that covered it once it arrived.

A dividend also shows its amount per share class, whether the amount is a
maximum, preliminary or fixed, and whether it still awaits approval. An
ex-date the company did not state, but that we calculated from the record
date, is labelled "Ex-Dividend (calculated)".

An AGM shows the dividend its board proposes, where we hold one, with our
estimate of the ex-date if the meeting approves it.`,
	Example: `  nfn calendar get ly89wavugvsl
  nfn calendar get ly89wavugvsl --format json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client := apiClientFromContext(cmd)
		f := formatterFromContext(cmd)

		event, _, err := client.GetCalendarEvent(cmd.Context(), args[0])
		if err != nil {
			return notFoundError(err, fmt.Sprintf("no calendar event has ID %q. Find one with 'nfn calendar list --ticker <ticker>'", args[0]))
		}

		if f.Format() == "json" {
			return f.RenderEnvelope(event, fmt.Sprintf("calendar event: %s", event.Title), breadcrumbsFor("nfn calendar get"))
		}

		f.RenderDetail(calendarFields(event))
		for _, line := range calendarNextSteps(event) {
			f.Println(line)
		}
		return nil
	},
}

// calendarFields runs from what the date is, to when, to whose it is. Blank
// fields are left out: most events carry no fiscal period, and a dividend
// often has only some of its dates announced.
func calendarFields(e *api.CalendarEvent) []output.Field {
	var fields []output.Field
	add := func(key, value string) {
		if value != "" {
			fields = append(fields, output.Field{Key: key, Value: value})
		}
	}
	add("ID", e.ID)
	add("Title", e.Title)
	add("Description", e.Description)
	add("Type", calendarTypeLabel(e.EventType))
	add("Fiscal Period", fiscalPeriod(e.FiscalPeriod))
	add("When", calendarDetailWhen(e))
	add("Status", e.Status)
	add("Date Changed", detailTime(e.ScheduledAtChangedAt))
	if c := calendarIssuer(e); c.Name != "" {
		add("Company", handleLines([]api.Company{c}))
	} else {
		add("Company", c.ID)
	}
	add("Country", e.Country)
	// In the order a shareholder meets them: the ex-date decides who is paid.
	if d := e.Dividend; d != nil {
		add("Ex-Dividend", calendarDay(d.ExDate))
		// Only ever shown beside no stated date, and never under its label: the
		// company did not announce it.
		if d.ExDate == "" && d.CalculatedExDate != "" {
			add("Ex-Dividend (calculated)", calendarDay(d.CalculatedExDate)+", from the record date")
		}
		add("Record Date", calendarDay(d.RecordDate))
		add("Payment Date", calendarDay(d.PaymentDate))
		add("Amount", dividendAmounts(d.Amounts, d.AmountsVary))
		add("Amount Basis", humanize(d.AmountBasis))
		if d.Proposed {
			add("Proposed", "Yes, awaiting approval")
		}
		add("Dividend Kind", humanize(d.Kind))
		add("Declared", calendarDay(d.DeclarationDate))
	}
	if p := e.ProposedDividend; p != nil {
		add("Proposed Dividend", dividendAmounts(p.Amounts, false))
		if p.EstimatedExDate != "" {
			add("Ex-Dividend (estimated)", calendarDay(p.EstimatedExDate)+", if approved")
		}
	}
	add("Source", calendarSource(e.Source))
	if c := e.CoverageEvent; c != nil {
		covered := c.Title
		if c.Significance != "" {
			covered += " (" + humanize(c.Significance) + ")"
		}
		add("Covered By", covered)
	}
	add("Updated", detailTime(e.UpdatedAt))
	return fields
}

// dividendAmounts is one line per share class. A currency the source did not
// state is left out rather than guessed.
func dividendAmounts(amounts []api.DividendAmount, vary bool) string {
	if len(amounts) == 0 {
		if vary {
			return "Varies by share class or fund (amounts not listed)"
		}
		return ""
	}
	lines := make([]string, 0, len(amounts)+1)
	for _, a := range amounts {
		line := "not stated"
		if a.Amount != "" {
			line = strings.TrimSpace(a.Amount + " " + a.Currency)
		}
		if a.CapitalReturnAmount != "" {
			line += " (of which " + strings.TrimSpace(a.CapitalReturnAmount+" "+a.Currency) + " return of capital)"
		}
		if a.PaidAmount != "" {
			line += " (paid as " + strings.TrimSpace(a.PaidAmount+" "+a.PaidCurrency) + ")"
		}
		if a.ShareClass != "" {
			line = a.ShareClass + ": " + line
		}
		lines = append(lines, line)
	}
	if vary {
		lines = append(lines, "Differs between classes or funds, or some are not listed")
	}
	return strings.Join(lines, "\n")
}

func calendarSource(s *api.CalendarSource) string {
	if s == nil {
		return ""
	}
	name := s.Name
	if name == "" {
		name = humanize(s.Type)
	} else if s.Type == "company_website" {
		name += " (company website)"
	}
	if s.URL != "" {
		name += " · " + s.URL
	}
	return name
}

func calendarNextSteps(e *api.CalendarEvent) []string {
	var steps []nextStep
	c := calendarIssuer(e)
	if handle := companyHandle(c); handle != "" {
		steps = append(steps, nextStep{"The company:", "nfn companies get " + shellArg(handle)})
	}
	if e.SourceArticleID != "" {
		steps = append(steps, nextStep{"Where it was announced:", "nfn articles get " + e.SourceArticleID})
	}
	if e.CoverageEvent != nil && e.CoverageEvent.ID != "" {
		steps = append(steps, nextStep{"How it was covered:", "nfn events get " + e.CoverageEvent.ID})
	}
	switch {
	case c.TickerSymbol != "":
		steps = append(steps, nextStep{"Its other dates:", "nfn calendar list --ticker " + shellArg(c.TickerSymbol)})
	case c.ID != "":
		steps = append(steps, nextStep{"Its other dates:", "nfn calendar list --company " + c.ID})
	}
	return formatNextSteps(steps)
}

// calendarIssuer is the event's issuer as a Company, so the company helpers
// apply. Only the ID is known when the API withholds the inline issuer.
func calendarIssuer(e *api.CalendarEvent) api.Company {
	c := api.Company{ID: e.CompanyID}
	if e.Company != nil {
		c.Name, c.TickerSymbol = e.Company.Name, e.Company.Ticker
	}
	return c
}

func buildCalendarParams(cmd *cobra.Command) url.Values {
	params := url.Values{}

	if v, _ := cmd.Flags().GetString("ticker"); v != "" {
		params.Set("ticker", v)
	}
	if v, _ := cmd.Flags().GetString("company"); v != "" {
		params.Set("company", v)
	}
	if v, _ := cmd.Flags().GetString("country"); v != "" {
		params.Set("country", v)
	}
	if v, _ := cmd.Flags().GetString("market"); v != "" {
		params.Set("market", v)
	}
	if v, _ := cmd.Flags().GetString("domicile"); v != "" {
		params.Set("domicile", v)
	}
	if v, _ := cmd.Flags().GetString("exchange"); v != "" {
		params.Set("exchange", v)
	}
	if v, _ := cmd.Flags().GetString("index"); v != "" {
		params.Set("index", v)
	}
	if v, _ := cmd.Flags().GetString("sector"); v != "" {
		params.Set("sector", v)
	}
	if v, _ := cmd.Flags().GetString("market-segment"); v != "" {
		params.Set("market_segment", v)
	}
	if v, _ := cmd.Flags().GetString("event-type"); v != "" {
		params.Set("event_type", v)
	}
	if v, _ := cmd.Flags().GetString("status"); v != "" {
		params.Set("status", v)
	}
	if v, _ := cmd.Flags().GetString("scheduled-after"); v != "" {
		params.Set("scheduled_after", v)
	}
	if v, _ := cmd.Flags().GetString("scheduled-before"); v != "" {
		params.Set("scheduled_before", v)
	}
	if v, _ := cmd.Flags().GetString("updated-after"); v != "" {
		params.Set("updated_after", v)
	}
	if v, _ := cmd.Flags().GetString("dividend-by"); v != "" {
		params.Set("dividend_by", v)
	}
	if v, _ := cmd.Flags().GetString("watchlist-id"); v != "" {
		params.Set("watchlist", v)
	}
	if v, _ := cmd.Flags().GetInt("limit"); v > 0 {
		params.Set("limit", fmt.Sprintf("%d", v))
	}
	if v, _ := cmd.Flags().GetString("cursor"); v != "" {
		params.Set("cursor", v)
	}
	if v, _ := cmd.Flags().GetString("fields"); v != "" {
		params.Set("fields", v)
	}

	return params
}

// windowed is whether the request set its own start; without one the API
// lists only upcoming dates, which the footer says so an empty page is not
// read as "none ever". dividendBy is the --dividend-by value, if any: the
// table then shows the date the window was on.
func renderCalendarEvents(f *output.Formatter, events []api.CalendarEvent, pagination *api.Pagination, planLimited *bool, windowed bool, dividendBy string) error {
	if f.Format() == "json" {
		rows, err := narrowJSON(f.Fields(), events)
		if err != nil {
			return err
		}
		result := map[string]interface{}{"calendar_events": rows}
		if pagination != nil {
			result["pagination"] = paginationJSON(pagination)
		}
		addPlanLimited(result, planLimited)
		if dividendBy != "" {
			result["dividend_by"] = dividendBy
		}
		summary := planLimitedSummary(countNoun(len(events), calendarNoun), planLimited)
		return f.RenderEnvelope(result, summary, breadcrumbsFor("nfn calendar list"))
	}

	// Every upcoming date is scheduled, so the column appears only when a row
	// says otherwise. A --fields selection without status leaves it blank,
	// which is not a change of status either.
	showStatus := f.Fields()["status"]
	for _, e := range events {
		if e.Status != "" && e.Status != "scheduled" {
			showStatus = true
		}
	}

	columns := []string{"ID", "When", "Type", "Company", "Title"}
	colFields := [][]string{{"id"}, {"local_time", "scheduled_at", "timezone", "date_precision"}, {"event_type"}, {"company", "company_id"}, {"title"}}
	byColumn := map[string]string{"payment": "Paid", "ex": "Ex-Dividend"}[dividendBy]
	if byColumn != "" {
		columns = append(columns[:2], append([]string{byColumn}, columns[2:]...)...)
		colFields = append(colFields[:2], append([][]string{{"dividend"}}, colFields[2:]...)...)
	}
	if showStatus {
		columns = append(columns, "Status")
		colFields = append(colFields, []string{"status"})
	}
	now := time.Now()
	rows := make([][]string, len(events))
	for i, e := range events {
		rows[i] = []string{e.ID, calendarListWhen(e, now), calendarTypeLabel(e.EventType), calendarCompanyCell(e), e.Title}
		if byColumn != "" {
			rows[i] = append(rows[i][:2], append([]string{dividendByDate(e.Dividend, dividendBy, now)}, rows[i][2:]...)...)
		}
		if showStatus {
			rows[i] = append(rows[i], e.Status)
		}
	}
	columns, rows = narrowColumns(f.Fields(), columns, rows, colFields)
	f.RenderFit(columns, rows, output.Layout{Flex: "Title", Drop: []string{"Status", "Type", "Company"}, Floor: 20})
	if note := noColumnNote(fieldsWithoutColumn(f.Fields(), colFields)); note != "" {
		f.Println(note)
	}
	footer := listFooter{
		noun:       calendarNoun,
		getCmd:     "nfn calendar get",
		pagination: pagination,
		emptyHint:  "Try a wider window, or fewer filters.",
	}
	if dividendBy != "" {
		footer.emptyHint = "Dividends without a " + map[string]string{"payment": "payment date", "ex": "stated or calculated ex-date"}[dividendBy] + " are left out, so this does not mean none are due."
	}
	if !windowed {
		footer.notes = append(footer.notes, "from today")
		// A capped plan serves only upcoming dates whatever the window, so
		// widening it would not help there.
		if !isPlanLimited(planLimited) {
			footer.emptyHint = fmt.Sprintf("Only upcoming dates are listed; add --scheduled-after %d-01-01 to include past ones.", now.Year())
		}
	}
	for _, e := range events {
		if e.DatePrecision == "exact" {
			footer.notes = append(footer.notes, "times are each issuer's local time")
			break
		}
	}
	footer.print(f, len(events))
	if isPlanLimited(planLimited) {
		f.Println(planLimitedNote)
	}
	return nil
}

// calendarWindowed reports whether the request lifts the API's default of
// listing only dates from today onward: either end of a window does, and so
// does a sync, which is a change feed over past dates too.
func calendarWindowed(params url.Values) bool {
	return params.Get("scheduled_after") != "" || params.Get("scheduled_before") != "" || params.Get("updated_after") != ""
}

// withWhenFields makes a narrowed table request fetch what the When column is
// drawn from, whichever of those fields was named: local_time for the issuer's
// date and date_precision for whether it has a time. Only the columns the user
// named are shown, so the extra fields change nothing else.
func withWhenFields(params url.Values) {
	if fields := params.Get("fields"); fields != "" {
		params.Set("fields", fields+",local_time,date_precision")
	}
}

// dividendByDate is the date a --dividend-by window matched on. An ex-date we
// calculated is marked as ours.
func dividendByDate(d *api.Dividend, by string, now time.Time) string {
	if d == nil {
		return ""
	}
	day, mark := d.PaymentDate, ""
	if by == "ex" {
		day = d.ExDate
		if day == "" && d.CalculatedExDate != "" {
			day, mark = d.CalculatedExDate, " (calc.)"
		}
	}
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	layout := "Mon 2 Jan"
	if t.Year() != now.Year() {
		layout = "2 Jan 2006"
	}
	return t.Format(layout) + mark
}

// validateDividendBy holds --dividend-by to the API's rules, so a mistake
// names the flag rather than coming back as a 400.
func validateDividendBy(cmd *cobra.Command) error {
	by, _ := cmd.Flags().GetString("dividend-by")
	if by == "" {
		return nil
	}
	if by != "payment" && by != "ex" {
		return fmt.Errorf("--dividend-by must be payment or ex (got %q)", by)
	}
	for _, name := range []string{"scheduled-after", "scheduled-before"} {
		v, _ := cmd.Flags().GetString(name)
		if v == "" {
			return fmt.Errorf("--dividend-by needs both --scheduled-after and --scheduled-before")
		}
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return fmt.Errorf("--%s must be a date such as 2027-01-31 with --dividend-by (got %q)", name, v)
		}
	}
	if v, _ := cmd.Flags().GetString("updated-after"); v != "" {
		return fmt.Errorf("--dividend-by cannot be combined with --updated-after")
	}
	if v, _ := cmd.Flags().GetString("event-type"); v != "" && v != "dividend" {
		return fmt.Errorf("--dividend-by returns dividend events only: leave out --event-type or set it to dividend")
	}
	return nil
}

// calendarTypes are the calendar's event types, as --event-type takes them and
// in the words a listing uses, short enough to keep the Type column narrow.
var calendarTypes = [][2]string{
	{"earnings_report", "Earnings"},
	{"earnings_call", "Earnings call"},
	{"agm", "AGM"},
	{"egm", "EGM"},
	{"dividend", "Dividend"},
	{"capital_markets_day", "Capital markets day"},
	{"trading_update", "Trading update"},
	{"conference_presentation", "Conference"},
	{"ma_announcement", "M&A"},
	{"ma_offer_deadline", "Offer deadline"},
	{"ma_completion", "M&A completion"},
	{"listing", "Listing"},
	{"delisting", "Delisting"},
}

// calendarTypeLabel falls back to the slug in words for a type this build does
// not know, rather than a blank.
func calendarTypeLabel(slug string) string {
	for _, t := range calendarTypes {
		if t[0] == slug {
			return t[1]
		}
	}
	return humanize(slug)
}

func calendarTypeSlugs() string {
	slugs := make([]string, len(calendarTypes))
	for i, t := range calendarTypes {
		slugs[i] = t[0]
	}
	return strings.Join(slugs, ", ")
}

// fiscalPeriod turns q3_2026 into Q3 2026.
func fiscalPeriod(p string) string {
	return strings.ToUpper(humanize(p))
}

// calendarCompanyCell names the issuer by ticker, which is how a listing is
// scanned, falling back to the name for an unlisted issuer and to the raw
// company_id when the issuer is withheld or --fields dropped it.
func calendarCompanyCell(e api.CalendarEvent) string {
	switch {
	case e.Company != nil && e.Company.Ticker != "":
		return e.Company.Ticker
	case e.Company != nil && e.Company.Name != "":
		return output.Ellipsize(e.Company.Name, 20)
	default:
		return e.CompanyID
	}
}

// calendarLocal is when the event falls in the issuer's own timezone, which
// local_time carries. scheduled_at is UTC, where a date stored at local
// midnight falls on the day before, so it is only a fallback.
func calendarLocal(e api.CalendarEvent) (time.Time, bool) {
	for _, s := range []string{e.LocalTime, e.ScheduledAt} {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// calendarListWhen is the day, with the weekday since a calendar is read by
// week, and the time only when one was announced: a day-precision date sits
// at a nominal midnight that means "some time that day".
func calendarListWhen(e api.CalendarEvent, now time.Time) string {
	t, ok := calendarLocal(e)
	if !ok {
		return e.LocalTime
	}
	layout := "Mon 2 Jan"
	if t.Year() != now.Year() {
		layout = "2 Jan 2006"
	}
	if e.DatePrecision == "exact" {
		layout += " 15:04"
	}
	return t.Format(layout)
}

// calendarDetailWhen says outright when no time has been announced, and names
// the city whose clock an announced time is on.
func calendarDetailWhen(e *api.CalendarEvent) string {
	t, ok := calendarLocal(*e)
	if !ok {
		return e.LocalTime
	}
	day := t.Format("Mon 2 Jan 2006")
	if e.DatePrecision != "exact" {
		return day + ", time not announced"
	}
	return fmt.Sprintf("%s, %s %s", day, t.Format("15:04"), zoneClock(e.Timezone, t))
}

// zoneClock names a timezone the way people say it: "Stockholm time" for
// Europe/Stockholm, falling back to the offset's abbreviation.
func zoneClock(tz string, t time.Time) string {
	if i := strings.LastIndex(tz, "/"); i >= 0 {
		return humanize(tz[i+1:]) + " time"
	}
	return t.Format("MST")
}

// calendarDay renders a bare API date (2026-10-05) with its weekday.
func calendarDay(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return t.Format("Mon 2 Jan 2006")
}

func init() {
	calendarListCmd.Flags().String("ticker", "", "Filter by company ticker (comma-separated, max 25, e.g. VOLV-B,ERIC-B); every value must resolve or the request errors")
	calendarListCmd.Flags().String("company", "", "Filter by company ID (comma-separated, max 25; reaches unlisted companies with no ticker); every value must resolve or the request errors")
	calendarListCmd.Flags().String("country", "", "Filter by the event's own country (comma-separated ISO2): the issuer's country, falling back to the source's")
	calendarListCmd.Flags().String("market", "", "Filter by listing-venue country (comma-separated ISO2, e.g. SE,NO): issuers with an active equity listing on an exchange in these countries, including foreign-domiciled issuers")
	calendarListCmd.Flags().String("domicile", "", "Filter by legal domicile country (comma-separated ISO2, e.g. SE,NO): reaches unlisted issuers, excludes foreign-domiciled issuers listed locally")
	calendarListCmd.Flags().String("exchange", "", "Filter by exchange MIC code (comma-separated, e.g. XSTO,XCSE)")
	calendarListCmd.Flags().String("index", "", "Filter by stock index ID or symbol (e.g. OMXS30)")
	calendarListCmd.Flags().String("sector", "", "Filter by company sector (e.g. Financials)")
	addMarketSegmentFlag(calendarListCmd)
	calendarListCmd.Flags().String("event-type", "", "Filter by event type (comma-separated): "+calendarTypeSlugs())
	calendarListCmd.Flags().String("status", "", "Filter by status (scheduled, published, cancelled)")
	calendarListCmd.Flags().String("scheduled-after", "", "Start of the scheduled-time window. A bare date (2026-10-01) is that calendar date in the issuer's own timezone, inclusive; an ISO 8601 datetime (2026-10-01T00:00:00Z, or with a UTC offset) is that exact instant, at or after")
	calendarListCmd.Flags().String("scheduled-before", "", "End of the scheduled-time window. A bare date (2026-10-31) is that calendar date in the issuer's own timezone, inclusive of the whole day; an ISO 8601 datetime (2026-11-01T00:00:00Z, or with a UTC offset) is that exact instant, strictly before")
	calendarListCmd.Flags().String("updated-after", "", "ISO 8601 datetime for incremental sync")
	calendarListCmd.Flags().String("dividend-by", "", "Make the window filter dividends on another date: payment (when paid) or ex (stated ex-date, else calculated). Needs both window ends as dates; dividend events only")
	calendarListCmd.Flags().String("watchlist-id", "", "Only show events for companies in this watchlist (see 'nfn watchlists list')")
	addPaginationFlags(calendarListCmd)
	addFieldsFlagFor(calendarListCmd, "calendar_event")

	calendarCmd.AddCommand(calendarListCmd)
	calendarCmd.AddCommand(calendarGetCmd)
	rootCmd.AddCommand(calendarCmd)
}

var calendarNoun = [2]string{"calendar event", "calendar events"}

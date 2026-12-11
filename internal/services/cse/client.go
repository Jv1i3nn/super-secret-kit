// Package cse drives a works council (CSE) website hosted on the ProwebCE
// platform and the advent calendar game it embeds (wonder.prowebce.net).
package cse

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	loginPath  = "/com/login?clear="
	CookieFile = "cse_cookies.json" // session kept between runs, in the client dir
	// NothingToOpen starts the outcome of OpenTodayCase when the box was
	// already open.
	NothingToOpen = "Nothing to open"
	debugDir      = "cse-debug"
)

var (
	formRe       = regexp.MustCompile(`(?is)<form\b([^>]*)>(.*?)</form>`)
	inputRe      = regexp.MustCompile(`(?is)<input\b([^>]*)>`)
	attrRe       = regexp.MustCompile(`([\w\[\]:.-]+)\s*=\s*"([^"]*)"`)
	wonderRe     = regexp.MustCompile(`https://wonder\.prowebce\.net[^"'\s<>]*`)
	linkRe       = regexp.MustCompile(`(?i)(?:href|src)="([^"]*(?:wonder|advent)[^"]*)"`)
	boardRe      = regexp.MustCompile(`/advent-calendar/(\d+)`)
	tokenRe      = regexp.MustCompile(`jwtUserToken\s*=\s*"([^"]+)"`)
	bearerRe     = regexp.MustCompile(`(?i)(bearer(?:=|%3D))[A-Za-z0-9._~+/-]+`)
	resultLinkRe = regexp.MustCompile(`/show-(?:past-)?attempt/\d+$`)
	assetRe      = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|svg|webp|ico|css|js|woff2?)(\?|$)`)
	// email choices of the MFA page: <input type="radio" ... value="P" /> jo***oe@example.com
	emailChoiceRe = regexp.MustCompile(`(?is)<input\b[^>]*type="radio"[^>]*value="([^"]*)"[^>]*>\s*([^<\s]+@[^<\s]+)`)
)

// ErrLoginRejected means the site refused the stored login or password.
var ErrLoginRejected = errors.New("login rejected")

// Second-factor forms: pick the address to email the code to, then type it.
const (
	emailForm = "od_mfa_confirm_email"
	codeForm  = "od_mfa_confirm_code"
)

// form is an HTML form reduced to what a scripted submit needs.
type form struct {
	attrs  map[string]string
	fields url.Values // hidden inputs, ready to post
}

func parseAttrs(s string) map[string]string {
	attrs := map[string]string{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		attrs[strings.ToLower(m[1])] = html.UnescapeString(m[2])
	}
	return attrs
}

func parseForms(page string) []form {
	var forms []form
	for _, fm := range formRe.FindAllStringSubmatch(page, -1) {
		f := form{attrs: parseAttrs(fm[1]), fields: url.Values{}}
		for _, im := range inputRe.FindAllStringSubmatch(fm[2], -1) {
			a := parseAttrs(im[1])
			if a["name"] != "" && strings.EqualFold(a["type"], "hidden") {
				f.fields.Set(a["name"], a["value"])
			}
		}
		forms = append(forms, f)
	}
	return forms
}

func findNamedForm(page, name string) *form {
	for _, f := range parseForms(page) {
		if f.attrs["name"] == name {
			return &f
		}
	}
	return nil
}

func hasLoginForm(page string) bool {
	return findNamedForm(page, "com-login") != nil
}

// emailChoices maps each radio value of the MFA page to its masked address.
func emailChoices(page string) map[string]string {
	choices := map[string]string{}
	for _, m := range emailChoiceRe.FindAllStringSubmatch(page, -1) {
		choices[m[1]] = html.UnescapeString(m[2])
	}
	return choices
}

// MatchMasked tells whether email fits a masked address like jo***oe@example.com.
func MatchMasked(masked, email string) bool {
	first, last := strings.Index(masked, "*"), strings.LastIndex(masked, "*")
	if first < 0 {
		return strings.EqualFold(masked, email)
	}
	email = strings.ToLower(email)
	return len(email) >= len(masked)-(last-first+1) &&
		strings.HasPrefix(email, strings.ToLower(masked[:first])) &&
		strings.HasSuffix(email, strings.ToLower(masked[last+1:]))
}

// findGameLink returns the link from the CSE advent page to the game: a link
// to the advent calendar itself if any, else the first wonder or advent link
// that is not an asset (image, script, stylesheet).
func findGameLink(page string) string {
	var links []string
	links = append(links, wonderRe.FindAllString(page, -1)...)
	for _, m := range linkRe.FindAllStringSubmatch(page, -1) {
		links = append(links, m[1])
	}
	first := ""
	for _, link := range links {
		link = html.UnescapeString(link)
		if assetRe.MatchString(link) {
			continue
		}
		if strings.Contains(link, "advent-calendar") {
			return link
		}
		if first == "" {
			first = link
		}
	}
	return first
}

// signedOut tells whether the CSE sent us to its login or second-factor steps.
func signedOut(u *url.URL, page string) bool {
	return strings.Contains(u.Path, "login") || hasLoginForm(page) ||
		findNamedForm(page, emailForm) != nil || findNamedForm(page, codeForm) != nil
}

// Box states of the advent calendar.
const (
	boxMissing = iota // no box for that day, or markup not recognized
	boxToOpen
	boxOpened
)

// boxState finds the box of day in the calendar page by its number:
// <a class="day  current-day" href=".../attempt?bearer=..."><span class="day-picto"></span><span class="day-number">8</span>
// It also returns the result of the draw shown on the box, if any.
func boxState(calendar string, day int) (int, string) {
	re := regexp.MustCompile(fmt.Sprintf(`(<(?:a|span)\b[^>]*\bclass="day\b[^>]*>)\s*<span class="day-picto"></span>\s*<span class="day-number">%d</span>\s*(?:<span class="day-detail">([^<]*)</span>)?`, day))
	m := re.FindStringSubmatch(calendar)
	if m == nil {
		return boxMissing, ""
	}
	attrs := parseAttrs(m[1])
	classes := attrs["class"]
	link, _, _ := strings.Cut(attrs["href"], "?")
	// Opened only with proof: an opening class or a link to the result. Any
	// other markup is ambiguous and reported as not recognized.
	switch {
	case strings.Contains(classes, "opened"), resultLinkRe.MatchString(link):
		return boxOpened, drawResult(classes, m[2])
	case (strings.Contains(classes, "current-day") || strings.Contains(classes, "today-case")) && strings.HasSuffix(link, "/attempt"):
		return boxToOpen, classes
	}
	return boxMissing, classes
}

// drawResult reads the result of an opened box: its classes tell lost or won
// (opened-lost-day), its detail is the text the site shows ("Oups...").
func drawResult(classes, detail string) string {
	result := "result unknown (" + strings.Join(strings.Fields(classes), " ") + ")"
	switch {
	case strings.Contains(classes, "lost"):
		result = "lost"
	case strings.Contains(classes, "won"), strings.Contains(classes, "win"):
		result = "won"
	}
	if detail = strings.TrimSpace(html.UnescapeString(detail)); detail != "" {
		result += ": " + detail
	}
	return result
}

// stripQuery hides the query of a link, which may carry a bearer token.
func stripQuery(link string) string {
	path, _, _ := strings.Cut(link, "?")
	return path
}

// storedCookie is a cookie as the site set it, with the HTTPS URL that set it:
// restored through that URL, it keeps its scope and attributes.
type storedCookie struct {
	Origin string       `json:"origin"`
	Cookie *http.Cookie `json:"cookie"`
}

// recordingJar is a cookie jar that only accepts cookies set over HTTPS and
// remembers them, since cookiejar.Jar cannot list what it holds.
type recordingJar struct {
	*cookiejar.Jar
	mu      sync.Mutex
	cookies map[string]storedCookie
}

func (j *recordingJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u.Scheme != "https" {
		return
	}
	j.Jar.SetCookies(u, cookies)
	origin := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, ck := range cookies {
		stored := *ck
		stored.Raw, stored.Unparsed, stored.RawExpires = "", nil, ""
		if stored.MaxAge > 0 {
			stored.Expires, stored.MaxAge = time.Now().Add(time.Duration(stored.MaxAge)*time.Second), 0
		}
		key := cookieKey(u, &stored)
		if stored.MaxAge < 0 || (!stored.Expires.IsZero() && stored.Expires.Before(time.Now())) {
			delete(j.cookies, key)
			continue
		}
		j.cookies[key] = storedCookie{Origin: origin.String(), Cookie: &stored}
	}
}

// cookieKey identifies a cookie as cookiejar.Jar does: one set by a host and
// replaced or deleted by another, through their parent domain, is one entry.
func cookieKey(u *url.URL, ck *http.Cookie) string {
	domain := strings.ToLower(strings.TrimPrefix(ck.Domain, "."))
	if domain == "" {
		domain = strings.ToLower(u.Hostname())
	}
	path := ck.Path
	if path == "" || path[0] != '/' { // default path, RFC 6265 5.1.4
		path = "/"
		if i := strings.LastIndex(u.Path, "/"); i > 0 {
			path = u.Path[:i]
		}
	}
	return domain + ";" + path + ";" + ck.Name
}

// redactBearer hides the bearer token an error may quote before it reaches the
// cron log or a notification: the query of the failed URL goes, whatever its
// parameters, and a bearer left in the message (an unreadable redirect is
// quoted there), even URL-encoded, is masked.
func redactBearer(err error) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		urlErr.URL = stripQuery(urlErr.URL)
	}
	if !bearerRe.MatchString(err.Error()) {
		return err
	}
	return errors.New(bearerRe.ReplaceAllString(err.Error(), "${1}REDACTED"))
}

// Client keeps the CSE session cookies between runs so the emailed
// second-factor code is only needed when the session expires.
type Client struct {
	http      *http.Client
	jar       *recordingJar
	dir       string
	adventURL *url.URL // CSE page linking to the advent calendar
}

// NewClient keeps its session in dir. adventURL is the CSE page linking to
// the advent calendar; the login form is looked up on the same host. Only
// HTTPS is used, and forms are only posted to that host.
func NewClient(dir, adventURL string) (*Client, error) {
	u, err := url.Parse(adventURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("invalid CSE advent page URL %q: an https:// URL is required", adventURL)
	}
	inner, _ := cookiejar.New(nil) // never fails with nil options
	jar := &recordingJar{Jar: inner, cookies: map[string]storedCookie{}}
	c := &Client{jar: jar, dir: dir, adventURL: u}
	c.http = &http.Client{Jar: jar, Timeout: 30 * time.Second, CheckRedirect: c.checkRedirect}
	c.loadCookies()
	return c, nil
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	switch {
	case len(via) >= 10:
		return errors.New("stopped after 10 redirects")
	case req.URL.Scheme != "https":
		return fmt.Errorf("refused redirect to %s over %s", req.URL.Host, req.URL.Scheme)
	case via[0].Method == http.MethodPost && req.URL.Host != c.adventURL.Host:
		return fmt.Errorf("refused form redirect to %s", req.URL.Host)
	}
	// Go sends the previous URL as Referer, with the game token in its query.
	if ref := req.Header.Get("Referer"); ref != "" {
		req.Header.Set("Referer", stripQuery(ref))
	}
	return nil
}

func (c *Client) loadCookies() {
	data, err := os.ReadFile(filepath.Join(c.dir, CookieFile))
	if err != nil {
		return
	}
	var stored []storedCookie
	if json.Unmarshal(data, &stored) != nil {
		return // older format: sign in again
	}
	for _, sc := range stored {
		origin, err := url.Parse(sc.Origin)
		if err == nil && sc.Cookie != nil {
			c.jar.SetCookies(origin, []*http.Cookie{sc.Cookie}) // ignores non-HTTPS origins
		}
	}
}

// SignedInBefore tells whether the saved session holds cookies set by origin
// (scheme://host): they are only saved once signed in to that site.
func SignedInBefore(dir, origin string) bool {
	data, err := os.ReadFile(filepath.Join(dir, CookieFile))
	if err != nil {
		return false
	}
	var stored []storedCookie
	if json.Unmarshal(data, &stored) != nil {
		return false
	}
	for _, sc := range stored {
		u, err := url.Parse(sc.Origin)
		if err == nil && strings.EqualFold(u.Scheme+"://"+u.Host, origin) {
			return true
		}
	}
	return false
}

func (c *Client) saveCookies() error {
	c.jar.mu.Lock()
	stored := make([]storedCookie, 0, len(c.jar.cookies))
	for _, sc := range c.jar.cookies {
		if sc.Cookie.Expires.IsZero() || sc.Cookie.Expires.After(time.Now()) {
			stored = append(stored, sc)
		}
	}
	c.jar.mu.Unlock()
	data, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.dir, CookieFile), data, 0600)
}

// dump keeps a page on disk to debug a site change; it never fails the run.
func (c *Client) dump(name, page string) string {
	dir := filepath.Join(c.dir, debugDir)
	path := filepath.Join(dir, name+".html")
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(path, []byte(page), 0600) != nil {
		return ""
	}
	return path
}

func (c *Client) do(req *http.Request) (string, *url.URL, error) {
	if req.URL.Scheme != "https" {
		return "", nil, fmt.Errorf("refused request to %s over %s", req.URL.Host, req.URL.Scheme)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64)")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", nil, redactBearer(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", nil, err
	}
	if resp.StatusCode >= 400 {
		return string(body), resp.Request.URL, fmt.Errorf("%s returned HTTP %d", resp.Request.URL.Path, resp.StatusCode)
	}
	return string(body), resp.Request.URL, nil
}

func (c *Client) get(rawURL string) (string, *url.URL, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return "", nil, err
	}
	return c.do(req)
}

func (c *Client) post(base *url.URL, action string, values url.Values) (string, *url.URL, error) {
	target, err := base.Parse(action)
	if err != nil {
		return "", nil, err
	}
	if target.Scheme != "https" || target.Host != c.adventURL.Host {
		return "", nil, fmt.Errorf("refused to post a form to %s://%s", target.Scheme, target.Host)
	}
	req, err := http.NewRequest(http.MethodPost, target.String(), strings.NewReader(values.Encode()))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

// Login signs in with login/password. When the CSE wants a second factor,
// chooseEmail picks the address to send the code to among the masked ones
// the site shows, then askCode returns the emailed code.
func (c *Client) Login(login, password string, chooseEmail func(masked []string) (string, error), askCode func() (string, error)) error {
	loginURL, _ := c.adventURL.Parse(loginPath) // constant relative path: cannot fail
	page, u, err := c.get(loginURL.String())
	if err != nil {
		return fmt.Errorf("failed to load login page: %w", err)
	}
	loginForm := findNamedForm(page, "com-login")
	if loginForm == nil {
		return fmt.Errorf("login form not found (page saved to %s)", c.dump("login", page))
	}
	loginForm.fields.Set("authentication[login]", login)
	loginForm.fields.Set("authentication[password]", password)

	page, u, err = c.post(u, loginForm.attrs["action"], loginForm.fields)
	if err != nil {
		return fmt.Errorf("failed to submit login: %w", err)
	}
	if hasLoginForm(page) {
		return fmt.Errorf("%w (page saved to %s)", ErrLoginRejected, c.dump("login-rejected", page))
	}

	if f := findNamedForm(page, emailForm); f != nil {
		choices := emailChoices(page)
		if len(choices) == 0 {
			return fmt.Errorf("no email address found on the second-factor page (page saved to %s)", c.dump("email-form", page))
		}
		masked := make([]string, 0, len(choices))
		for _, m := range choices {
			masked = append(masked, m)
		}
		sort.Strings(masked)
		email, err := chooseEmail(masked)
		if err != nil {
			return err
		}
		email = strings.TrimSpace(email)
		var matches []string
		for value, m := range choices {
			if MatchMasked(m, email) {
				matches = append(matches, value)
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("%s must match exactly one of %s", email, strings.Join(masked, ", "))
		}
		choice := matches[0]
		f.fields.Set(emailForm+"[chooseEmail]", choice)
		f.fields.Set(emailForm+"[confirmEmail]", email)
		f.fields.Set(emailForm+"[submit]", "")
		if page, u, err = c.post(u, f.attrs["action"], f.fields); err != nil {
			return fmt.Errorf("failed to submit email address: %w", err)
		}
		if findNamedForm(page, emailForm) != nil {
			return fmt.Errorf("email address rejected (page saved to %s)", c.dump("email-rejected", page))
		}
		if findNamedForm(page, codeForm) == nil {
			return fmt.Errorf("code form not found after choosing the email (page saved to %s)", c.dump("after-email", page))
		}
	}

	if f := findNamedForm(page, codeForm); f != nil {
		code, err := askCode()
		if err != nil {
			return err
		}
		f.fields.Set(codeForm+"[confirmCode]", strings.TrimSpace(code))
		f.fields.Set(codeForm+"[submit]", "")
		page, _, err = c.post(u, f.attrs["action"], f.fields)
		if err != nil {
			return fmt.Errorf("failed to submit email code: %w", err)
		}
		if findNamedForm(page, codeForm) != nil {
			return fmt.Errorf("email code rejected (page saved to %s)", c.dump("code-rejected", page))
		}
	}

	return c.saveCookies()
}

// OpenTodayCase opens the advent calendar box of day (today's day of month,
// the only box the game lets you open). login is called when the stored
// session is missing or expired. It returns a one-line outcome.
func (c *Client) OpenTodayCase(day int, login func() error) (string, error) {
	page, u, err := c.get(c.adventURL.String())
	if err != nil {
		return "", fmt.Errorf("failed to load CSE advent page: %w", err)
	}
	if signedOut(u, page) {
		// Seen once after hours of idle: the first request bounced to the
		// login page while the next one was signed in. Retry before asking
		// for a login, which needs the emailed code.
		if page, u, err = c.get(c.adventURL.String()); err != nil {
			return "", fmt.Errorf("failed to load CSE advent page: %w", err)
		}
	}
	if signedOut(u, page) {
		if loginErr := login(); loginErr != nil {
			return "", loginErr
		}
		if page, u, err = c.get(c.adventURL.String()); err != nil {
			return "", fmt.Errorf("failed to load CSE advent page: %w", err)
		}
		if signedOut(u, page) {
			return "", fmt.Errorf("still not signed in after login (page saved to %s)", c.dump("advent-page", page))
		}
	}
	if saveErr := c.saveCookies(); saveErr != nil {
		return "", fmt.Errorf("failed to save CSE session: %w", saveErr)
	}

	link := findGameLink(page)
	if link == "" {
		return "", fmt.Errorf("advent calendar link not found (page saved to %s)", c.dump("advent-page", page))
	}
	gameURL, err := u.Parse(link)
	if err != nil {
		return "", fmt.Errorf("invalid advent calendar link: %w", redactBearer(err))
	}
	game, gu, err := c.get(gameURL.String())
	if err != nil {
		return "", fmt.Errorf("failed to open advent calendar: %w", err)
	}
	bearer := gu.Query().Get("bearer")
	if m := tokenRe.FindStringSubmatch(game); bearer == "" && m != nil {
		bearer = m[1] // the SSO redirect drops it from the URL, the page script keeps it
	}
	board := boardRe.FindStringSubmatch(gu.Path)
	if bearer == "" || board == nil {
		return "", fmt.Errorf("unexpected advent calendar URL %s (page saved to %s)", gu.Path, c.dump("game", game))
	}

	calendarURL := fmt.Sprintf("%s://%s/fr/play/advent-calendar/%s", gu.Scheme, gu.Host, board[1])
	query := "?bearer=" + url.QueryEscape(bearer)
	calendar, _, err := c.get(calendarURL + query)
	if err != nil {
		return "", fmt.Errorf("failed to load advent calendar: %w", err)
	}
	state, classes := boxState(calendar, day)
	switch state {
	case boxOpened:
		return fmt.Sprintf("%s: box %d is already open, %s", NothingToOpen, day, classes), nil
	case boxMissing:
		return "", fmt.Errorf("box %d not recognized in the advent calendar (page saved to %s)", day, c.dump("calendar", calendar))
	}

	result, ru, err := c.get(calendarURL + "/attempt" + query)
	if err != nil {
		return "", fmt.Errorf("failed to open today's box: %w", err)
	}
	// The attempt page can be an error page served with HTTP 200: only the
	// calendar tells whether the box is now open.
	calendar, _, err = c.get(calendarURL + query)
	if err != nil {
		return "", fmt.Errorf("failed to reload advent calendar: %w", err)
	}
	state, drawn := boxState(calendar, day)
	if state != boxOpened {
		return "", fmt.Errorf("box %d is not open after opening it, landed on %s (page saved to %s)", day, ru.Path, c.dump("attempt", result))
	}
	return fmt.Sprintf("Box %d opened, %s", day, drawn), nil
}

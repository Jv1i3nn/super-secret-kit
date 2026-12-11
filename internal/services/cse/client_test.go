package cse

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const loginPage = `<form name="com-login" method="post" action="/com/login" class="form-login"><input type="hidden" name="CSRFName" value="CSRFGuard_1" /><input type="hidden" name="CSRFToken" value="tok" />
<input type="text" id="authentication_login" name="authentication[login]" required="required" />
<input type="password" id="authentication_password" name="authentication[password]" />
<input type="button" value="Retour au site" name="backUrl" />
<input type="hidden" id="authentication__token" name="authentication[_token]" value="a&amp;b" /></form>
<form id="csrf-ajax-form" style="display:none;"><input type="hidden" name="CSRFName" value="x" /></form>`

// Signed-in home page: holds an unrelated POST form with text inputs.
const homePage = `<form method="post" class="form-horizontal"><input type="hidden" name="CSRFName" value="x" />
<input type="text" name="formulaire_0" value="DOE" /></form>
<form id="csrf-ajax-form"><input type="hidden" name="CSRFName" value="x" /></form>`

func TestParseForms(t *testing.T) {
	if !hasLoginForm(loginPage) || hasLoginForm(homePage) {
		t.Fatal("login form detection")
	}
	if findNamedForm(homePage, codeForm) != nil || findNamedForm(homePage, emailForm) != nil {
		t.Fatal("home page has no second-factor form")
	}

	f := parseForms(loginPage)[0]
	if f.fields.Get("authentication[_token]") != "a&b" || f.fields.Get("CSRFToken") != "tok" || f.fields.Has("backUrl") {
		t.Fatalf("login hidden fields: %v", f.fields)
	}
}

func TestFindGameLink(t *testing.T) {
	page := `<a href="https://wonder.prowebce.net/fr/play/advent-calendar/92?bearer=abc&amp;x=1">Jouer</a>`
	if got := findGameLink(page); got != "https://wonder.prowebce.net/fr/play/advent-calendar/92?bearer=abc&x=1" {
		t.Fatalf("absolute link: %q", got)
	}
	if got := findGameLink(`<iframe src="/com/wonder/sso?game=92"></iframe>`); got != "/com/wonder/sso?game=92" {
		t.Fatalf("relative link: %q", got)
	}
	page = `<img src="https://wonder.prowebce.net/build/banner.png"><a href="/com/page/advent-rules">Rules</a><a href="/com/wonder/sso?url=%2Ffr%2Fplay%2Fadvent-calendar%2F92">Play</a>`
	if got := findGameLink(page); got != "/com/wonder/sso?url=%2Ffr%2Fplay%2Fadvent-calendar%2F92" {
		t.Fatalf("calendar link not preferred over asset and menu links: %q", got)
	}
}

func TestEmailChoice(t *testing.T) {
	page := `<form name="od_mfa_confirm_email" method="post"><div class="radio"><label for="c0"><input type="radio" id="c0" name="od_mfa_confirm_email[chooseEmail]" required="required" value="P" checked="checked" /> jo***oe@example.org</label></div><div class="radio"><label for="c1"><input type="radio" id="c1" name="od_mfa_confirm_email[chooseEmail]" required="required" value="S" /> jo*****oe@example.com</label></div>
<input type="email" name="od_mfa_confirm_email[confirmEmail]" /></form>`
	choices := emailChoices(page)
	if choices["P"] != "jo***oe@example.org" || choices["S"] != "jo*****oe@example.com" {
		t.Fatalf("choices: %v", choices)
	}
	if findNamedForm(page, emailForm) == nil {
		t.Fatal("email confirmation form not found")
	}
	if !MatchMasked(choices["S"], "John.Doe@example.com") || MatchMasked(choices["P"], "john.doe@example.com") || MatchMasked(choices["P"], "joe@example.org") {
		t.Fatal("masked email matching")
	}
}

func TestPageToken(t *testing.T) {
	page := "<script>\n    const jwtUserTokenRefresh = \"/fr/play/user/refresh\";\n    var jwtUserToken = \"eyJ.abc.def\";\n</script>"
	if m := tokenRe.FindStringSubmatch(page); len(m) < 2 || m[1] != "eyJ.abc.def" {
		t.Fatalf("token: %v", m)
	}
}

func TestBoxState(t *testing.T) {
	// Markup of the real calendar on December 8th, bearer removed.
	calendar := `<div class="day-container"><a class="day  past-day opened-lost-day" href="/fr/play/advent-calendar/92/show-past-attempt/1?bearer=x"><span class="day-picto"></span><span class="day-number">7</span><span class="day-detail">Oups...</span></a></div>` +
		`<div class="day-container"><a class="day  current-day" href="/fr/play/advent-calendar/92/attempt?bearer=x"><span class="day-picto"></span><span class="day-number">8</span><span class="day-detail">Éclater</span></a></div>` +
		`<div class="day-container"><span class="day "><span class="day-picto"></span><span class="day-number">9</span><span class="day-detail"></span></span></div>` +
		`<div class="day-container"><a class="day  current-day" href="/fr/play/advent-calendar/92/show-attempt/2?bearer=x"><span class="day-picto"></span><span class="day-number">10</span></a></div>` +
		`<div class="day-container"><a class="day current-day opened-won-day" href="/fr/play/advent-calendar/92/attempt?bearer=x"><span class="day-picto"></span><span class="day-number">11</span></a></div>` +
		`<div class="day-container"><a class="day  past-day" href="/fr/play/advent-calendar/92/attempt?bearer=x"><span class="day-picto"></span><span class="day-number">12</span></a></div>` +
		`<div class="day-container"><span class="day current-day"><span class="day-picto"></span><span class="day-number">13</span></span></div>` +
		`<div class="day-container"><span class="day day-empty"></span></div>`
	// 12 (past, no result) and 13 (today, no link) are ambiguous: not reported as opened.
	for day, want := range map[int]int{7: boxOpened, 8: boxToOpen, 9: boxMissing, 10: boxOpened, 11: boxOpened, 12: boxMissing, 13: boxMissing, 17: boxMissing} {
		if got, classes := boxState(calendar, day); got != want {
			t.Errorf("day %d: state %d (%q), want %d", day, got, classes, want)
		}
	}
	if _, result := boxState(calendar, 7); result != "lost: Oups..." {
		t.Errorf("day 7 result: %q", result)
	}
	if _, result := boxState(calendar, 11); result != "won" {
		t.Errorf("day 11 result: %q", result)
	}
	if _, result := boxState(calendar, 10); result != "result unknown (day current-day)" {
		t.Errorf("day 10 result: %q", result)
	}
}

func TestSignedOut(t *testing.T) {
	home, _ := url.Parse("https://cse.example.com/com/page/1")
	if signedOut(home, homePage) {
		t.Fatal("home page taken for signed out")
	}
	if !signedOut(home, `<form name="od_mfa_confirm_code" method="post"></form>`) {
		t.Fatal("second-factor page taken for signed in")
	}
	login, _ := url.Parse("https://cse.example.com/login_site.php?back_url=%2Fcom")
	if !signedOut(login, "") {
		t.Fatal("login redirect taken for signed in")
	}
}

// tlsClient returns a client for an HTTPS test server, keeping its session in
// a temporary dir.
func tlsClient(t *testing.T, srv *httptest.Server, dir string) *Client {
	c, err := NewClient(dir, srv.URL+"/com/page/1")
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = srv.Client().Transport
	return c
}

func TestSessionCookies(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/com", Secure: true, HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "old", Value: "x", Path: "/", MaxAge: -1})
	}))
	defer srv.Close()
	dir := t.TempDir()

	c := tlsClient(t, srv, dir)
	if _, _, err := c.get(srv.URL + "/com/page/1"); err != nil {
		t.Fatal(err)
	}
	if err := c.saveCookies(); err != nil {
		t.Fatal(err)
	}
	var stored []storedCookie
	data, _ := os.ReadFile(filepath.Join(dir, CookieFile))
	if json.Unmarshal(data, &stored) != nil || len(stored) != 1 || !strings.HasPrefix(stored[0].Origin, "https://") ||
		!stored[0].Cookie.HttpOnly || !stored[0].Cookie.Secure || stored[0].Cookie.Path != "/com" {
		t.Fatalf("stored cookies: %s", data)
	}

	u, _ := url.Parse(srv.URL + "/com/page/1")
	restored := tlsClient(t, srv, dir)
	if got := restored.jar.Cookies(u); len(got) != 1 || got[0].Value != "abc" {
		t.Fatalf("restored cookies: %v", got)
	}
	if got := restored.jar.Cookies(&url.URL{Scheme: "https", Host: "other.example.com", Path: "/com"}); len(got) != 0 {
		t.Fatalf("cookie sent to another host: %v", got)
	}

	// A cookie claiming a plain HTTP origin is not restored.
	data = []byte(`[{"origin":"http://` + u.Host + `/com","cookie":{"Name":"sid","Value":"abc"}}]`)
	if err := os.WriteFile(filepath.Join(dir, CookieFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tlsClient(t, srv, dir).jar.Cookies(u); len(got) != 0 {
		t.Fatalf("HTTP-origin cookie restored: %v", got)
	}
}

func TestRequestChecks(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-http":
			http.Redirect(w, r, "http://"+r.Host+"/", http.StatusFound)
		case "/to-other":
			http.Redirect(w, r, "https://other.example.com/", http.StatusFound)
		}
	}))
	defer srv.Close()
	c := tlsClient(t, srv, t.TempDir())
	base, _ := url.Parse(srv.URL + "/com/login")

	if _, err := NewClient(t.TempDir(), "http://cse.example.com/com/page/1"); err == nil {
		t.Error("plain HTTP advent page accepted")
	}
	if _, _, err := c.post(base, "https://other.example.com/login", url.Values{"password": {"secret"}}); err == nil {
		t.Error("form posted to another host")
	}
	if _, _, err := c.post(base, "/to-other", nil); err == nil || !strings.Contains(err.Error(), "refused form redirect") {
		t.Errorf("form redirect to another host: %v", err)
	}
	if _, _, err := c.get(srv.URL + "/to-http"); err == nil || !strings.Contains(err.Error(), "refused redirect") {
		t.Errorf("redirect to HTTP: %v", err)
	}
	if _, _, err := c.get("https://127.0.0.1:1/attempt?bearer=secret-token"); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("bearer in error: %v", err)
	}
}

func TestCookieIdentity(t *testing.T) {
	inner, _ := cookiejar.New(nil)
	jar := &recordingJar{Jar: inner, cookies: map[string]storedCookie{}}
	game, _ := url.Parse("https://wonder.example.com/fr/play")
	cse, _ := url.Parse("https://cse.example.com/com/page")

	// Set by one host, replaced then deleted by another through the parent domain.
	jar.SetCookies(game, []*http.Cookie{{Name: "S", Value: "old", Domain: ".example.com", Path: "/"}})
	jar.SetCookies(cse, []*http.Cookie{{Name: "S", Value: "new", Domain: "example.com", Path: "/"}})
	if len(jar.cookies) != 1 {
		t.Fatalf("replaced cookie stored twice: %v", jar.cookies)
	}
	for _, sc := range jar.cookies {
		if sc.Cookie.Value != "new" {
			t.Fatalf("stored value %q", sc.Cookie.Value)
		}
	}
	jar.SetCookies(cse, []*http.Cookie{{Name: "S", Domain: "example.com", Path: "/", MaxAge: -1}})
	if len(jar.cookies) != 0 {
		t.Fatalf("deleted cookie kept: %v", jar.cookies)
	}

	// Without Path, cookies set from different directories are distinct.
	a, _ := url.Parse("https://cse.example.com/a/x")
	b, _ := url.Parse("https://cse.example.com/b/y")
	jar.SetCookies(a, []*http.Cookie{{Name: "P", Value: "a"}})
	jar.SetCookies(b, []*http.Cookie{{Name: "P", Value: "b"}})
	if len(jar.cookies) != 2 {
		t.Fatalf("default-path cookies merged: %v", jar.cookies)
	}
}

func TestRedactBearer(t *testing.T) {
	for _, err := range []error{
		// As url.Parse reports a link with an invalid escape.
		&url.Error{Op: "parse", URL: "https://wonder.example.com/fr/play/%zz?bearer=secret-token&x=1", Err: url.EscapeError("%zz")},
		// A failed request to a URL nesting the token, URL-encoded.
		&url.Error{Op: "Get", URL: "https://wonder.example.com/login?next=%2Ffr%2Fplay%3Fbearer%3Dsecret-token", Err: errors.New("timeout")},
		// An unreadable redirect, quoted in the message itself.
		errors.New(`Get "/fr": parse "https://wonder.example.com/%zz?Bearer=secret-token": invalid URL escape`),
	} {
		if got := redactBearer(err).Error(); strings.Contains(got, "secret-token") {
			t.Errorf("token left in %q", got)
		}
	}
	if redactBearer(nil) != nil {
		t.Error("nil error changed")
	}
}

func TestRedirectReferer(t *testing.T) {
	var referer string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/game" {
			http.Redirect(w, r, "/landing", http.StatusFound)
			return
		}
		referer = r.Referer()
	}))
	defer srv.Close()
	c := tlsClient(t, srv, t.TempDir())
	if _, _, err := c.get(srv.URL + "/game?bearer=secret-token"); err != nil {
		t.Fatal(err)
	}
	if referer != srv.URL+"/game" {
		t.Fatalf("Referer after redirect: %q", referer)
	}
}

func TestLoginStopsBeforeEmailingCode(t *testing.T) {
	var emailPosted bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/com/login":
			fmt.Fprint(w, `<form name="com-login" method="post" action="/com/login_check"></form>`)
		case r.Method == http.MethodPost && r.URL.Path == "/com/login_check":
			fmt.Fprint(w, `<form name="od_mfa_confirm_email" method="post" action="/com/od-mfa/email"><div class="radio"><label for="c0"><input type="radio" id="c0" name="od_mfa_confirm_email[chooseEmail]" value="P" /> jo***oe@example.org</label></div></form>`)
		case r.URL.Path == "/com/od-mfa/email":
			emailPosted = true
		}
	}))
	defer srv.Close()

	stop := errors.New("no terminal")
	askCode := func() (string, error) { t.Fatal("code asked"); return "", nil }
	err := tlsClient(t, srv, t.TempDir()).Login("john.doe", "secret", func([]string) (string, error) { return "", stop }, askCode)
	if !errors.Is(err, stop) || emailPosted {
		t.Fatalf("err=%v emailPosted=%v", err, emailPosted)
	}
}

func TestOpenTodayCaseSignedIn(t *testing.T) {
	const maintenance = `<html><body><h1>Maintenance en cours</h1></body></html>`
	const calendarLink = `<a href="/com/wonder/sso?url=%2Ffr%2Fplay%2Fadvent-calendar%2F92">Play</a>`
	for _, tt := range []struct {
		name, afterLogin string
		confirmed        bool
	}{
		{"login page again, e.g. a captcha", loginPage, false},
		{"maintenance page with HTTP 200", maintenance, false},
		{"page linking to the calendar", homePage + calendarLink, true},
	} {
		loggedIn := false
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !loggedIn {
				fmt.Fprint(w, loginPage)
				return
			}
			if r.URL.Path == "/com/page/1" {
				fmt.Fprint(w, tt.afterLogin)
			} // the game is not served: the run fails after the check
		}))
		calls := 0
		login := func() error { loggedIn = true; return nil }
		_, err := tlsClient(t, srv, t.TempDir()).OpenTodayCase(11, login, func() error { calls++; return nil })
		srv.Close()
		if err == nil {
			t.Fatalf("%s: no error", tt.name)
		}
		if confirmed := calls == 1; confirmed != tt.confirmed || calls > 1 {
			t.Fatalf("%s: credentials confirmed %d times (err=%v)", tt.name, calls, err)
		}
	}
}

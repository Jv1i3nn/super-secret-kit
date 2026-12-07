package cse

import (
	"net/url"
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
	calendar := `<script>var todayCase=$(".today-case")</script>` +
		`<div class="day-container"><a class="day  past-day opened-lost-day" href="/fr/play/advent-calendar/92/show-past-attempt/1"><span class="day-picto"></span><span class="day-number">7</span><span class="day-detail">Oups...</span></a></div>` +
		`<div class="day-container"><span class="day today-case"><span class="day-picto"></span><span class="day-number">8</span><span class="day-detail"></span></span></div>` +
		`<div class="day-container"><span class="day "><span class="day-picto"></span><span class="day-number">9</span><span class="day-detail"></span></span></div>` +
		`<div class="day-container"><span class="day current-day"><span class="day-picto"></span><span class="day-number">10</span></span></div>`
	for day, want := range map[int]int{7: boxOpened, 8: boxToOpen, 9: boxMissing, 10: boxMissing, 17: boxMissing} {
		if got, classes := boxState(calendar, day); got != want {
			t.Errorf("day %d: state %d (%q), want %d", day, got, classes, want)
		}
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

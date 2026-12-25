package session

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, value string) error
	Delete(service, user string) error
}

type Settings interface {
	AppSettings(context.Context) (clientID, country, redirect string, err error)
	SaveAppSettings(context.Context, string, string, string) error
	AccountCountry(context.Context) (string, error)
}

type App struct{ ClientID, Country, Redirect string }

var (
	ErrSetup       = errors.New("Configure the app with tidal auth setup --help.")
	ErrKeyring     = errors.New("Unlock Linux Secret Service or configure the app with tidal auth setup --help.")
	ErrSignedIn    = errors.New("Sign out with tidal auth logout before changing app settings.")
	ErrCredentials = errors.New("Check app credentials with tidal auth setup --help.")
)

const AppService = "tidal-cli/app"

// Assigned ISO 3166-1 alpha-2 codes. Regional groups and user-assigned
// codes do not identify a catalog country.
const countries = " AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE" +
	" BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD" +
	" CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM" +
	" DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF" +
	" GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU" +
	" ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN" +
	" KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME" +
	" MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA" +
	" NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM" +
	" PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI" +
	" SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK" +
	" TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI" +
	" VN VU WF WS YE YT ZA ZM ZW "

func validCountry(code string) bool {
	return len(code) == 2 && strings.Contains(countries, " "+code+" ")
}

func (a App) Valid() bool {
	if !validCountry(a.Country) || a.ClientID == "" || strings.IndexFunc(a.ClientID, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) >= 0 {
		return false
	}
	if a.Redirect == "" {
		return true
	}
	u, err := url.Parse(a.Redirect)
	if err != nil || !strings.HasPrefix(a.Redirect, "http://127.0.0.1:") || u.Hostname() != "127.0.0.1" || u.User != nil || u.Path == "" || strings.ContainsAny(a.Redirect, "?#") || u.String() != a.Redirect {
		return false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port > 0
}

func LoadApp(ctx context.Context, p Settings) (App, error) {
	id, country, redirect, err := p.AppSettings(ctx)
	if err != nil {
		return App{}, err
	}
	a := App{id, country, redirect}
	if !a.Valid() {
		return App{}, ErrSetup
	}
	return a, nil
}

func Setup(ctx context.Context, p Settings, ring Keyring, a App, secret string) error {
	if !a.Valid() {
		return ErrSetup
	}
	country, err := p.AccountCountry(ctx)
	if err != nil {
		return err
	}
	if country != "" {
		return ErrSignedIn
	}
	if strings.TrimSpace(secret) == "" {
		return ErrCredentials
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ring.Set(AppService, a.ClientID, secret); err != nil {
		return ErrKeyring
	}
	return p.SaveAppSettings(ctx, a.ClientID, a.Country, a.Redirect)
}

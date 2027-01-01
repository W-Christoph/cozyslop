package vpn

import (
	"regexp"
	"strings"
)

// ISO 3166's countries.
const countries = " AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ " +
	"CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR " +
	"GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP " +
	"KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ " +
	"NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ " +
	"TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS XK YE YT ZA ZM ZW "

func isCountry(code string) bool {
	return len(code) == 2 && strings.Contains(countries, " "+code+" ")
}

var (
	// Proton names the server in a comment of its configs: "# US-FREE#82".
	protonServer = regexp.MustCompile(`(?m)^\s*#\s*([A-Z]{2}(?:-[A-Z]+)*)#\d+\s*$`)
	codes        = regexp.MustCompile(`[A-Z]+`)
)

// guessCountry reads where a config leads from its name, as VPN services name
// the files, and its comments; "" if they do not say. A test finds out.
func guessCountry(name, config string) string {
	if m := protonServer.FindStringSubmatch(config); m != nil {
		name = m[1]
	}
	if strings.ContainsAny(name, " \t") {
		return "" // a person's words, not a file's name: "MY VPN" is not in Malaysia
	}
	country := ""
	for _, code := range codes.FindAllString(name, -1) {
		if isCountry(code) {
			country = code // the last: some lead through another country first, as CH-SE
		}
		if code == "US" {
			return code // a state follows, which may look like a country: US-CA
		}
	}
	return country
}

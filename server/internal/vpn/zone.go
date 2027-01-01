package vpn

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Time zones: websites compare a browser's with where its address is, and
// YouTube refuses to play if the two do not match. So a room is told the one
// of the place it goes out at (hub/zone.go).

// zones is each country's time zone; of several, the one most people live in.
// From tzdata's zone.tab.
const zones = " AD=Europe/Andorra AE=Asia/Dubai AF=Asia/Kabul AG=America/Antigua AI=America/Anguilla AL=Europe/Tirane AM=Asia/Yerevan AO=Africa/Luanda " +
	"AQ=Antarctica/McMurdo AR=America/Argentina/Buenos_Aires AS=Pacific/Pago_Pago AT=Europe/Vienna AU=Australia/Sydney AW=America/Aruba AX=Europe/Mariehamn " +
	"AZ=Asia/Baku BA=Europe/Sarajevo BB=America/Barbados BD=Asia/Dhaka BE=Europe/Brussels BF=Africa/Ouagadougou BG=Europe/Sofia BH=Asia/Bahrain " +
	"BI=Africa/Bujumbura BJ=Africa/Porto-Novo BL=America/St_Barthelemy BM=Atlantic/Bermuda BN=Asia/Brunei BO=America/La_Paz BQ=America/Kralendijk " +
	"BR=America/Sao_Paulo BS=America/Nassau BT=Asia/Thimphu BW=Africa/Gaborone BY=Europe/Minsk BZ=America/Belize CA=America/Toronto CC=Indian/Cocos " +
	"CD=Africa/Kinshasa CF=Africa/Bangui CG=Africa/Brazzaville CH=Europe/Zurich CI=Africa/Abidjan CK=Pacific/Rarotonga CL=America/Santiago CM=Africa/Douala " +
	"CN=Asia/Shanghai CO=America/Bogota CR=America/Costa_Rica CU=America/Havana CV=Atlantic/Cape_Verde CW=America/Curacao CX=Indian/Christmas " +
	"CY=Asia/Nicosia CZ=Europe/Prague DE=Europe/Berlin DJ=Africa/Djibouti DK=Europe/Copenhagen DM=America/Dominica DO=America/Santo_Domingo " +
	"DZ=Africa/Algiers EC=America/Guayaquil EE=Europe/Tallinn EG=Africa/Cairo EH=Africa/El_Aaiun ER=Africa/Asmara ES=Europe/Madrid ET=Africa/Addis_Ababa " +
	"FI=Europe/Helsinki FJ=Pacific/Fiji FK=Atlantic/Stanley FM=Pacific/Pohnpei FO=Atlantic/Faroe FR=Europe/Paris GA=Africa/Libreville GB=Europe/London " +
	"GD=America/Grenada GE=Asia/Tbilisi GF=America/Cayenne GG=Europe/Guernsey GH=Africa/Accra GI=Europe/Gibraltar GL=America/Nuuk GM=Africa/Banjul " +
	"GN=Africa/Conakry GP=America/Guadeloupe GQ=Africa/Malabo GR=Europe/Athens GS=Atlantic/South_Georgia GT=America/Guatemala GU=Pacific/Guam " +
	"GW=Africa/Bissau GY=America/Guyana HK=Asia/Hong_Kong HN=America/Tegucigalpa HR=Europe/Zagreb HT=America/Port-au-Prince HU=Europe/Budapest " +
	"ID=Asia/Jakarta IE=Europe/Dublin IL=Asia/Jerusalem IM=Europe/Isle_of_Man IN=Asia/Kolkata IO=Indian/Chagos IQ=Asia/Baghdad IR=Asia/Tehran " +
	"IS=Atlantic/Reykjavik IT=Europe/Rome JE=Europe/Jersey JM=America/Jamaica JO=Asia/Amman JP=Asia/Tokyo KE=Africa/Nairobi KG=Asia/Bishkek " +
	"KH=Asia/Phnom_Penh KI=Pacific/Tarawa KM=Indian/Comoro KN=America/St_Kitts KP=Asia/Pyongyang KR=Asia/Seoul KW=Asia/Kuwait KY=America/Cayman " +
	"KZ=Asia/Almaty LA=Asia/Vientiane LB=Asia/Beirut LC=America/St_Lucia LI=Europe/Vaduz LK=Asia/Colombo LR=Africa/Monrovia LS=Africa/Maseru " +
	"LT=Europe/Vilnius LU=Europe/Luxembourg LV=Europe/Riga LY=Africa/Tripoli MA=Africa/Casablanca MC=Europe/Monaco MD=Europe/Chisinau ME=Europe/Podgorica " +
	"MF=America/Marigot MG=Indian/Antananarivo MH=Pacific/Majuro MK=Europe/Skopje ML=Africa/Bamako MM=Asia/Yangon MN=Asia/Ulaanbaatar MO=Asia/Macau " +
	"MP=Pacific/Saipan MQ=America/Martinique MR=Africa/Nouakchott MS=America/Montserrat MT=Europe/Malta MU=Indian/Mauritius MV=Indian/Maldives " +
	"MW=Africa/Blantyre MX=America/Mexico_City MY=Asia/Kuala_Lumpur MZ=Africa/Maputo NA=Africa/Windhoek NC=Pacific/Noumea NE=Africa/Niamey " +
	"NF=Pacific/Norfolk NG=Africa/Lagos NI=America/Managua NL=Europe/Amsterdam NO=Europe/Oslo NP=Asia/Kathmandu NR=Pacific/Nauru NU=Pacific/Niue " +
	"NZ=Pacific/Auckland OM=Asia/Muscat PA=America/Panama PE=America/Lima PF=Pacific/Tahiti PG=Pacific/Port_Moresby PH=Asia/Manila PK=Asia/Karachi " +
	"PL=Europe/Warsaw PM=America/Miquelon PN=Pacific/Pitcairn PR=America/Puerto_Rico PS=Asia/Gaza PT=Europe/Lisbon PW=Pacific/Palau PY=America/Asuncion " +
	"QA=Asia/Qatar RE=Indian/Reunion RO=Europe/Bucharest RS=Europe/Belgrade RU=Europe/Moscow RW=Africa/Kigali SA=Asia/Riyadh SB=Pacific/Guadalcanal " +
	"SC=Indian/Mahe SD=Africa/Khartoum SE=Europe/Stockholm SG=Asia/Singapore SH=Atlantic/St_Helena SI=Europe/Ljubljana SJ=Arctic/Longyearbyen " +
	"SK=Europe/Bratislava SL=Africa/Freetown SM=Europe/San_Marino SN=Africa/Dakar SO=Africa/Mogadishu SR=America/Paramaribo SS=Africa/Juba " +
	"ST=Africa/Sao_Tome SV=America/El_Salvador SX=America/Lower_Princes SY=Asia/Damascus SZ=Africa/Mbabane TC=America/Grand_Turk TD=Africa/Ndjamena " +
	"TF=Indian/Kerguelen TG=Africa/Lome TH=Asia/Bangkok TJ=Asia/Dushanbe TK=Pacific/Fakaofo TL=Asia/Dili TM=Asia/Ashgabat TN=Africa/Tunis " +
	"TO=Pacific/Tongatapu TR=Europe/Istanbul TT=America/Port_of_Spain TV=Pacific/Funafuti TW=Asia/Taipei TZ=Africa/Dar_es_Salaam UA=Europe/Kyiv " +
	"UG=Africa/Kampala UM=Pacific/Midway US=America/New_York UY=America/Montevideo UZ=Asia/Tashkent VA=Europe/Vatican VC=America/St_Vincent " +
	"VE=America/Caracas VG=America/Tortola VI=America/St_Thomas VN=Asia/Ho_Chi_Minh VU=Pacific/Efate WF=Pacific/Wallis WS=Pacific/Apia XK=Europe/Belgrade " +
	"YE=Asia/Aden YT=Indian/Mayotte ZA=Africa/Johannesburg ZM=Africa/Lusaka ZW=Africa/Harare "

// stateZones are those of the US states that are not on New York's time.
var stateZones = map[string]string{
	"MI": "America/Detroit", "IN": "America/Indiana/Indianapolis",
	"AL": "America/Chicago", "AR": "America/Chicago", "IA": "America/Chicago", "IL": "America/Chicago",
	"KS": "America/Chicago", "LA": "America/Chicago", "MN": "America/Chicago", "MO": "America/Chicago",
	"MS": "America/Chicago", "ND": "America/Chicago", "NE": "America/Chicago", "OK": "America/Chicago",
	"SD": "America/Chicago", "TN": "America/Chicago", "TX": "America/Chicago", "WI": "America/Chicago",
	"CO": "America/Denver", "MT": "America/Denver", "NM": "America/Denver", "UT": "America/Denver", "WY": "America/Denver",
	"ID": "America/Boise", "AZ": "America/Phoenix",
	"CA": "America/Los_Angeles", "NV": "America/Los_Angeles", "OR": "America/Los_Angeles", "WA": "America/Los_Angeles",
	"AK": "America/Anchorage", "HI": "Pacific/Honolulu",
}

// cityZones are those of cities that are not on their country's time above.
var cityZones = map[string]string{
	"AU/Adelaide": "Australia/Adelaide", "AU/Brisbane": "Australia/Brisbane", "AU/Darwin": "Australia/Darwin",
	"AU/Hobart": "Australia/Hobart", "AU/Melbourne": "Australia/Melbourne", "AU/Perth": "Australia/Perth",
	"BR/Fortaleza": "America/Fortaleza", "BR/Manaus": "America/Manaus", "BR/Recife": "America/Recife",
	"CA/Calgary": "America/Edmonton", "CA/Edmonton": "America/Edmonton", "CA/Halifax": "America/Halifax",
	"CA/Vancouver": "America/Vancouver", "CA/Winnipeg": "America/Winnipeg",
}

var (
	// Mullvad's cities in the US: "Los Angeles, CA".
	cityState = regexp.MustCompile(`, ([A-Z]{2})$`)
	// Proton's servers there: "US-CA#12", or "wg-US-CA-12" as a file.
	nameState = regexp.MustCompile(`\bUS-([A-Z]{2})\b`)
)

// zoneOf is the time zone of a server by its country, city and name; "" if
// its country is not known.
func zoneOf(country, city, name string) string {
	if country == "US" {
		state := cityState.FindStringSubmatch(city)
		if state == nil {
			state = nameState.FindStringSubmatch(name)
		}
		if state != nil && stateZones[state[1]] != "" {
			return stateZones[state[1]]
		}
	}
	if zone := cityZones[country+"/"+city]; zone != "" {
		return zone
	}
	if !isCountry(country) {
		return ""
	}
	_, rest, _ := strings.Cut(zones, " "+country+"=")
	zone, _, _ := strings.Cut(rest, " ")
	return zone
}

// Zone is the time zone of where websites see the named room: that of its
// VPN's server, or without a VPN this server's own. "" if that server's
// country is not known. Not ok if this server's own could not be found out
// yet: ask again later.
func (m *Manager) Zone(ctx context.Context, name string) (zone string, ok bool) {
	m.mu.Lock()
	r := m.rooms[name]
	if r != nil && r.choice != "" {
		defer m.mu.Unlock()
		if s := m.servers[r.server]; s != nil {
			return zoneOf(s.country, s.city, s.name), true
		}
		p, _ := parsePlace(r.choice)
		return zoneOf(p.country, p.city, ""), true
	}
	m.mu.Unlock()
	country, ok := m.homeCountry(ctx)
	return zoneOf(country, "", ""), ok
}

const homeTime = 5 * time.Second

// homeCountry is the country websites see this server in, asked once.
func (m *Manager) homeCountry(ctx context.Context) (string, bool) {
	m.homeMu.Lock()
	defer m.homeMu.Unlock()
	if m.home != "" {
		return m.home, true
	}
	country, err := askCountry(ctx, m.traceURL)
	if err != nil {
		if !m.homeFailed && ctx.Err() == nil {
			slog.Warn("find out this server's country, for its rooms' time zone", "err", err)
			m.homeFailed = true
		}
		return "", false
	}
	m.home = country
	return country, true
}

func askCountry(ctx context.Context, page string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, homeTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if err != nil {
		return "", err
	}
	if _, country := readTrace(string(body)); country != "" {
		return country, nil
	}
	return "", fmt.Errorf("vpn: the page answered %d without a country", res.StatusCode)
}

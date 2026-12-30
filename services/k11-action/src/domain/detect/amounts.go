// Amounts of money in a text: a number next to the mark of a currency.

package detect

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	// most is the largest amount in hundredths that is told apart; everything above counts as it.
	most = 1<<53 - 1
	// amountWindow is how many bytes on either side of a mark can belong to an amount.
	amountWindow = 48
	// numeral is a number with groups of three after blanks, or with other marks between its digits.
	numeral = `(\d{1,3}(?: \d{3})+(?:[.,]\d+)?|\d+(?:[.,'\x{2019}]\d+)*)`
	// noCents is what stands for no cents, as in 100,-.
	noCents = `(?:[.,](?:--?|[\x{2013}\x{2014}]))?`
	// manyfold are the words for thousands and more.
	manyfold = `tsd\.?|tausend|thousand|mio\.?|millionen|millions?|mrd\.?|milliarden?|billionen|billions?|bn`
)

var (
	// marks are the marks of the currencies that detectors know. The last ones count only in capitals,
	// because they are words too: a try, or Sek. for seconds.
	marks = regexp.MustCompile(`(?i)€|£|(?:us)?\$|eur(?:os?)?|dollars?|pounds?|pfund|franken|francs?|usd|gbp|chf|` +
		`(?-i:SEK|NOK|DKK|ISK|PLN|CZK|HUF|RON|BGN|UAH|TRY|JPY|CNY)`)
	// byMark names the currency of a mark that is not its code.
	byMark = map[string]string{
		"€": "eur", "euro": "eur", "euros": "eur",
		"$": "usd", "us$": "usd", "dollar": "usd", "dollars": "usd",
		"£": "gbp", "pound": "gbp", "pounds": "gbp", "pfund": "gbp",
		"franken": "chf", "franc": "chf", "francs": "chf",
	}
	// ahead and behind find the number that stands directly before or behind a mark. One letter for
	// thousands or millions counts before a mark (250 TEUR), behind one only next to the number.
	ahead  = regexp.MustCompile(`(?i)(?:^|[^\d.,'\x{2019}])` + numeral + noCents + ` ?(` + manyfold + `|[tkm])? ?$`)
	behind = regexp.MustCompile(`(?i)^ ?` + numeral + `(?:(?: ?(` + manyfold + `)|([tkm]))(?:[^\pL\pN]|$)|\D|$)`)
)

// amount is an amount of money in hundredths of its currency.
type amount struct {
	currency   string
	hundredths int64
}

// amounts returns every amount in a folded text. A number between two marks counts for both.
func amounts(text string) []amount {
	var found []amount
	places := marks.FindAllStringIndex(text, -1)
	for index, place := range places {
		// Nothing goes across another mark, and a text full of marks is not searched again for each.
		from, to := max(0, place[0]-amountWindow), min(len(text), place[1]+amountWindow)
		if index > 0 {
			from = max(from, places[index-1][0])
		}
		if index+1 < len(places) {
			to = min(to, places[index+1][1])
		}
		before, mark, after := text[from:place[0]], text[place[0]:place[1]], text[place[1]:to]
		left := ahead.FindStringSubmatch(before)
		if isWord(mark) && left == nil && endsInLetter(before) || isWord(mark) && startsWithLetter(after) {
			continue // part of a word, such as Europa
		}
		currency := strings.ToLower(mark)
		if code, ok := byMark[currency]; ok {
			currency = code
		}
		if left != nil {
			found = append(found, amount{currency, hundredths(left[1], left[2])})
		}
		if right := behind.FindStringSubmatch(after); right != nil {
			found = append(found, amount{currency, hundredths(right[1], right[2]+right[3])})
		}
	}
	return found
}

// isWord reports whether a mark is a word and not a sign.
func isWord(mark string) bool { return isLetter(mark[0]) }

func startsWithLetter(text string) bool { return text != "" && isLetter(text[0]) }

func endsInLetter(text string) bool { return text != "" && isLetter(text[len(text)-1]) }

// hundredths reads a number the way it is written in German, English or Swiss texts. The last mark
// separates the cents if fewer or more than three digits follow it, if another kind of mark stands
// before it, or if nothing but a zero does. Otherwise all marks separate thousands: where a text can be
// read in two ways, the larger amount counts.
func hundredths(number, factor string) int64 {
	whole, part := number, ""
	if last := strings.LastIndexAny(number, ".,"); last >= 0 {
		before, after := number[:last], number[last+1:]
		otherMark := strings.Trim(before, plainDigits+number[last:last+1]) != ""
		if len(after) != 3 || otherMark || strings.Trim(before, "0") == "" {
			whole, part = before, after
		}
	}
	value, err := strconv.ParseInt(onlyDigits(whole)+(part + "00")[:2], 10, 64)
	if err != nil || value > most/times(factor) {
		return most
	}
	return value * times(factor)
}

// times returns what a word or a letter for thousands and more stands for. A billion is the English
// one; the German one is told by its plural Billionen.
func times(factor string) int64 {
	switch strings.ToLower(strings.TrimSuffix(factor, ".")) {
	case "":
		return 1
	case "t", "k", "tsd", "tausend", "thousand":
		return 1_000
	case "m", "mio", "million", "millions", "millionen":
		return 1_000_000
	case "billionen":
		return 1_000_000_000_000
	}
	return 1_000_000_000
}

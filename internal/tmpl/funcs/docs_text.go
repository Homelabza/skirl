// SPDX-License-Identifier: AGPL-3.0-only

package funcs

// docsText: the entries of the groups Text, Numbers, Dates and times,
// Regular expressions, Paths, Printing, Errors and Saved templates only.
var docsText = map[string]Doc{
	// Text
	"upper":      {Group: "Text", What: "Turns text into capitals.", Example: `{{ upper .status }}`},
	"lower":      {Group: "Text", What: "Turns text into small letters.", Example: `{{ lower .title }}`},
	"title":      {Group: "Text", What: "Starts each word with a capital and puts the rest of the word in small letters.", Example: `{{ title "DISK almost full" }}`},
	"trim":       {Group: "Text", What: "Removes spaces, tabs and line breaks from both ends of text.", Example: `[{{ trim "   pve-01  " }}]`},
	"trimAll":    {Group: "Text", What: "Removes any of the given characters from both ends of text; the characters come first and the text last.", Example: `{{ trimAll "#*" "##pve-01**" }}`},
	"trimPrefix": {Group: "Text", What: "Removes a piece from the start of text, if the text starts with it; the piece comes first and the text last, as in trimPrefix \"v\" .version.", Example: `{{ trimPrefix "https://" .url }}`},
	"trimSuffix": {Group: "Text", What: "Removes a piece from the end of text, if the text ends with it; the piece comes first and the text last.", Example: `{{ trimSuffix ".example.com" "pve-01.example.com" }}`},
	"trunc":      {Group: "Text", What: "Keeps the first N characters of text, or the last N when N is negative; it counts bytes, so an accented letter or an emoji counts as more than one, and it can cut one in half. In a saved template, shorten cuts by characters and marks the cut.", Example: `{{ trunc 4 .title }}`},
	"substr":     {Group: "Text", What: "Takes the part of text from one position up to (not including) another, counting from 0 in bytes, with the text last; a negative start means from the beginning, a negative end or one past the end means to the end, and a start past the end stops the template with an error.", Example: `{{ substr 5 11 .title }}`},
	"repeat":     {Group: "Text", What: "Repeats text a number of times, with the count first: at most 10,000 times and under 100,000 bytes in all, or the template stops with an error.", Example: `{{ repeat 3 "🔥" }} {{ .title }}`},
	"replace":    {Group: "Text", What: "Replaces every copy of one piece of text with another; the order is old, new, then the text, as in replace \"old\" \"new\" .text.", Example: `{{ replace "almost" "nearly" .title }}`},
	"contains":   {Group: "Text", What: "Tells whether text contains a piece (true or false); the piece comes first and the text last.", Example: `{{ if contains "full" .title }}Clean up {{ .host.name }}{{ end }}`},
	"hasPrefix":  {Group: "Text", What: "Tells whether text starts with a piece (true or false); the piece comes first and the text last.", Example: `{{ hasPrefix "https://" .url }}`},
	"hasSuffix":  {Group: "Text", What: "Tells whether text ends with a piece (true or false); the piece comes first and the text last.", Example: `{{ hasSuffix "/disks" .url }}`},
	"quote":      {Group: "Text", What: "Puts each value in double quotes, with any quote or backslash inside escaped, and joins them with spaces; a missing value is left out.", Example: `{{ quote .host.name .status }}`},
	"squote":     {Group: "Text", What: "Puts each value in single quotes, without escaping anything inside, and joins them with spaces; a missing value is left out.", Example: `{{ squote .host.name }}`},
	"cat":        {Group: "Text", What: "Joins values into one text with a space between each, leaving out missing ones.", Example: `{{ cat .host.name "has" .host.disk.free_gb "GB free" }}`},
	"indent":     {Group: "Text", What: "Puts a number of spaces (at most 100) in front of every line of text; the number comes first and the text last.", Example: `Tags:\n{{ indent 2 (join "\n" .tags) }}`},
	"nindent":    {Group: "Text", What: "The same as indent, but starts with a line break, so the indented text begins on a line of its own.", Example: `Tags:{{ nindent 2 (join "\n" .tags) }}`},
	"plural":     {Group: "Text", What: "Gives the first word when the count is exactly 1 and the second otherwise; the count comes last and must be a whole number, such as len gives.", Example: `{{ len .tags }} {{ plural "tag" "tags" (len .tags) }}`},
	"split":      {Group: "Text", What: "Splits text at each separator into a dictionary whose keys are _0, _1, _2 and so on; the separator comes first and the text last.", Example: `{{ (split "." "pve-01.example.com")._0 }}`},
	"splitList":  {Group: "Text", What: "Splits text at each separator into a list; the separator comes first and the text last.", Example: `{{ splitList "," "storage,pve,backup" }}`},
	"splitn":     {Group: "Text", What: "Splits text at the separator into at most N parts, in a dictionary keyed _0, _1 and so on, the last part keeping the rest; the order is separator, N, then the text.", Example: `{{ (splitn ":" 2 "error: disk: full")._1 }}`},

	// Numbers
	"add":       {Group: "Numbers", What: "Adds numbers together in whole numbers: anything after the decimal point is dropped first, so add 1.5 1.5 is 2.", Example: `{{ add .count 2 }}`},
	"add1":      {Group: "Numbers", What: "Adds 1 to a whole number (anything after the decimal point is dropped first).", Example: `{{ add1 .count }}`},
	"sub":       {Group: "Numbers", What: "Subtracts the second number from the first, in whole numbers.", Example: `{{ sub .count 1 }} more like this`},
	"mul":       {Group: "Numbers", What: "Multiplies numbers together in whole numbers: anything after the decimal point is dropped first, so 0.93 counts as 0.", Example: `{{ mul .host.disk.free_gb 1024 }} MB free`},
	"div":       {Group: "Numbers", What: "Divides the first number by the second in whole numbers, dropping the remainder; dividing by 0 stops the template with an error.", Example: `{{ div .host.disk.free_gb 2 }}`},
	"mod":       {Group: "Numbers", What: "The remainder after dividing the first whole number by the second; dividing by 0 stops the template with an error.", Example: `{{ mod 17 5 }}`},
	"max":       {Group: "Numbers", What: "Gives the largest of the numbers, in whole numbers (anything after the decimal point is dropped).", Example: `{{ max .count 5 1 }}`},
	"biggest":   {Group: "Numbers", What: "Another name for max: the largest of the numbers, in whole numbers.", Example: `{{ biggest 3 12 7 }}`},
	"min":       {Group: "Numbers", What: "Gives the smallest of the numbers, in whole numbers (anything after the decimal point is dropped).", Example: `{{ min .count 10 }}`},
	"maxf":      {Group: "Numbers", What: "Gives the largest of the numbers, keeping decimals.", Example: `{{ maxf .host.disk.used 0.9 }}`},
	"minf":      {Group: "Numbers", What: "Gives the smallest of the numbers, keeping decimals.", Example: `{{ minf .host.disk.used 0.95 }}`},
	"ceil":      {Group: "Numbers", What: "Rounds a number up to the next whole number.", Example: `{{ ceil 4.1 }}`},
	"floor":     {Group: "Numbers", What: "Rounds a number down to the whole number below it.", Example: `{{ floor 4.9 }}`},
	"round":     {Group: "Numbers", What: "Rounds a number to the given number of decimal places; a third number sets where rounding up starts (0.5 unless given).", Example: `{{ round 3.14159 2 }}`},
	"randInt":   {Group: "Numbers", What: "Picks a random whole number from the first number up to but not including the second; the second must be larger, or the template stops with an error.", Example: `{{ randInt 1 100 }}`, Varies: true},
	"atoi":      {Group: "Numbers", What: "Turns text into a whole number; text that is not a whole number gives 0.", Example: `{{ atoi "0042" }}`},
	"toDecimal": {Group: "Numbers", What: "Reads a number written in octal (base 8), such as a file permission, and gives it as an ordinary number; 0 if it is not octal.", Example: `{{ toDecimal "0755" }}`},

	// Dates and times
	"now":            {Group: "Dates and times", What: "The current date and time on the server.", Example: `{{ now | date "2006-01-02 15:04" }}`, Varies: true},
	"date":           {Group: "Dates and times", What: "Writes a time in a layout spelled with Go's reference time, Mon Jan 2 15:04:05 2006, in the server's time zone; the layout comes first, and anything that is not a time (a number from the message included) counts as now.", Example: `{{ toDate "02/01/2006 15:04" "26/11/2026 03:12" | date "Mon 2 Jan 2006, 15:04" }}`},
	"dateInZone":     {Group: "Dates and times", What: "The same as date, in a named time zone such as Europe/Berlin given last; an unknown zone counts as UTC.", Example: `{{ dateInZone "Mon 2 Jan 15:04 MST" (toDate "2006-01-02T15:04:05Z07:00" .started) "Africa/Johannesburg" }}`},
	"htmlDate":       {Group: "Dates and times", What: "Writes a time as a date in the form 2026-11-26, in the server's time zone; anything that is not a time counts as now.", Example: `{{ toDate "02/01/2006" "26/11/2026" | htmlDate }}`},
	"htmlDateInZone": {Group: "Dates and times", What: "The same as htmlDate, in a named time zone given after the time; an unknown zone counts as UTC.", Example: `{{ htmlDateInZone (toDate "2006-01-02T15:04:05Z07:00" .started) "America/New_York" }}`},
	"toDate":         {Group: "Dates and times", What: "Reads text as a time, using a layout spelled with Go's reference time (2006-01-02T15:04:05Z07:00 reads times like .started); the layout comes first, text without its own zone is read in the server's, and text that does not fit gives the zero time, 1 January of year 1.", Example: `{{ toDate "2006-01-02T15:04:05Z07:00" .started }}`},
	"mustToDate":     {Group: "Dates and times", What: "The same as toDate, but text that does not fit the layout stops the template with an error instead of giving the zero time.", Example: `{{ mustToDate "2006-01-02" "2026-11-26" | htmlDate }}`},
	"dateModify":     {Group: "Dates and times", What: "Moves a time by a length of time such as 2h, -30m or 1h30m; the length comes first, and one that cannot be read leaves the time as it was.", Example: `{{ .started | toDate "2006-01-02T15:04:05Z07:00" | dateModify "2h" }}`},
	"mustDateModify": {Group: "Dates and times", What: "The same as dateModify, but a length of time that cannot be read stops the template with an error.", Example: `{{ .started | toDate "2006-01-02T15:04:05Z07:00" | mustDateModify "-30m" }}`},
	"ago":            {Group: "Dates and times", What: "How long ago a time was, to the second, as in 2h5m10s; anything that is not a time counts as now.", Example: `{{ ago (toDate "2006-01-02T15:04:05Z07:00" .started) }}`, Varies: true},
	"duration":       {Group: "Dates and times", What: "Writes a number of seconds as a length of time such as 1h30m0s; the seconds must be text, since a plain number (one from the message included) counts as 0, so pass a number through toString first.", Example: `{{ duration "5400" }}`},
	"durationRound":  {Group: "Dates and times", What: "Shortens a length of time such as 2h30m to its largest whole unit (y, mo, d, h, m or s); given a time, it does this to how long ago the time was.", Example: `{{ durationRound "2h30m" }}`},
	"unixEpoch":      {Group: "Dates and times", What: "Turns a time into Unix time: the number of seconds since 1 January 1970, UTC.", Example: `{{ toDate "2006-01-02T15:04:05Z07:00" .started | unixEpoch }}`},

	// Regular expressions
	"regexMatch":                 {Group: "Regular expressions", What: "Tells whether text matches a pattern (true or false); the pattern comes first, and a pattern that is not valid gives false.", Example: `{{ regexMatch "^pve-[0-9]+$" .host.name }}`},
	"mustRegexMatch":             {Group: "Regular expressions", What: "The same as regexMatch, but a pattern that is not valid stops the template with an error instead of giving false.", Example: `{{ if mustRegexMatch "(?i)disk" .title }}storage{{ end }}`},
	"regexFind":                  {Group: "Regular expressions", What: "Gives the first part of text that matches a pattern, or nothing; the pattern comes first, and a pattern that is not valid stops the template with an error.", Example: `{{ regexFind "[0-9]+%" "disk at 93% on pve-01" }}`},
	"mustRegexFind":              {Group: "Regular expressions", What: "The same as regexFind; both stop the template with an error when the pattern is not valid.", Example: `{{ mustRegexFind "pve-[0-9]+" "alert from pve-01 at 03:12" }}`},
	"regexFindAll":               {Group: "Regular expressions", What: "Gives a list of the parts of text that match a pattern, at most N of them (-1 for all); the order is pattern, text, N, and a pattern that is not valid stops the template with an error.", Example: `{{ regexFindAll "sd[a-z][0-9]" "errors on sda1, sdb2 and sdc3" 2 }}`},
	"mustRegexFindAll":           {Group: "Regular expressions", What: "The same as regexFindAll; both stop the template with an error when the pattern is not valid.", Example: `{{ mustRegexFindAll "[0-9]+" "sda1 sdb2 sdc3" -1 }}`},
	"regexReplaceAll":            {Group: "Regular expressions", What: "Replaces every match of a pattern; the order is pattern, text, replacement (the text is in the middle), and in the replacement $1 or ${name} stands for a bracketed part of the match.", Example: `{{ regexReplaceAll "pve-([0-9]+)" .host.name "node $1" }}`},
	"mustRegexReplaceAll":        {Group: "Regular expressions", What: "The same as regexReplaceAll; both stop the template with an error when the pattern is not valid.", Example: `{{ mustRegexReplaceAll " +" "too   many    spaces" " " }}`},
	"regexReplaceAllLiteral":     {Group: "Regular expressions", What: "The same as regexReplaceAll, but the replacement is used exactly as written, so $1 stays $1.", Example: `{{ regexReplaceAllLiteral "pve-([0-9]+)" .host.name "$1" }}`},
	"mustRegexReplaceAllLiteral": {Group: "Regular expressions", What: "The same as regexReplaceAllLiteral; both stop the template with an error when the pattern is not valid.", Example: `{{ mustRegexReplaceAllLiteral "\\.example\\.com$" "pve-01.example.com" "" }}`},
	"regexSplit":                 {Group: "Regular expressions", What: "Splits text wherever a pattern matches, into a list of at most N parts (-1 for all); the order is pattern, text, N.", Example: `{{ regexSplit "[,;] *" "storage, pve;backup" -1 }}`},
	"mustRegexSplit":             {Group: "Regular expressions", What: "The same as regexSplit; both stop the template with an error when the pattern is not valid.", Example: `{{ mustRegexSplit " +" "sda  sdb   sdc" -1 }}`},
	"regexQuoteMeta":             {Group: "Regular expressions", What: "Escapes the characters that have a meaning in a pattern, so that the text is matched exactly as written.", Example: `{{ regexQuoteMeta "pve-01.example.com" }}`},

	// Paths
	"base":     {Group: "Paths", What: "The last part of a path or web address, after the final slash.", Example: `{{ base .url }}`},
	"dir":      {Group: "Paths", What: "Everything in a path but its last part.", Example: `{{ dir "/var/log/syslog" }}`},
	"clean":    {Group: "Paths", What: "Tidies a path: removes doubled slashes and works out . and .. parts.", Example: `{{ clean "/var//log/../lib/./docker" }}`},
	"ext":      {Group: "Paths", What: "The extension of a file name, from its last dot.", Example: `{{ ext "backup-2026-11-26.tar.gz" }}`},
	"isAbs":    {Group: "Paths", What: "Tells whether a path starts at the top, with a slash (true or false).", Example: `{{ isAbs "/var/log" }}`},
	"osBase":   {Group: "Paths", What: "The same as base, by the rules of the server's operating system: on Linux and macOS exactly base, on Windows a backslash also separates the parts.", Example: `{{ osBase "/srv/backups/pve-01.tar.gz" }}`},
	"osDir":    {Group: "Paths", What: "The same as dir, by the rules of the server's operating system (on Windows a backslash also separates the parts).", Example: `{{ osDir "/srv/backups/pve-01.tar.gz" }}`},
	"osClean":  {Group: "Paths", What: "The same as clean, by the rules of the server's operating system (on Windows the result uses backslashes).", Example: `{{ osClean "/srv//backups/../logs" }}`},
	"osExt":    {Group: "Paths", What: "The same as ext, by the rules of the server's operating system.", Example: `{{ osExt "/srv/reports/disk-usage.csv" }}`},
	"osIsAbs":  {Group: "Paths", What: "The same as isAbs, by the rules of the server's operating system (on Windows a path needs a drive letter, as in C:\\, to count).", Example: `{{ osIsAbs "backups/today" }}`},
	"urlParse": {Group: "Paths", What: "Splits a web address into a dictionary of its parts: scheme, host, hostname, path, query, fragment, userinfo and opaque; an address that cannot be read stops the template with an error.", Example: `{{ (urlParse .url).host }}`},
	"urlJoin":  {Group: "Paths", What: "Builds a web address from a dictionary of parts like the one urlParse gives; each part must be text.", Example: `{{ urlJoin (dict "scheme" "https" "host" .host.name "path" "/status" "query" "full=1") }}`},

	// Printing
	"print":   {Group: "Printing", What: "Writes its values one after another, with a space only between two values that are both not text.", Example: `{{ print .host.name " is " .status }}`},
	"println": {Group: "Printing", What: "Writes its values with a space between each and a line break at the end.", Example: `{{ println .host.name .status }}{{ .title }}`},
	"printf":  {Group: "Printing", What: "Fills values into a pattern: %s for text, %v for any value, %.2f for a number with two decimals and %% for a percent sign; widths and precisions stay under 1000, lists and dictionaries are refused, and so is a pattern that could make more than 1 MB of text.", Example: `{{ printf "%s: %.0f GB free (%.2f used)" .host.name .host.disk.free_gb .host.disk.used }}`},

	// Errors
	"fail": {Group: "Errors", What: "Stops the template with the given message as its error, so nothing is sent; put it inside an if.", Example: `{{ if not .host }}{{ fail "no host in the message" }}{{ end }}`, Varies: true},

	// Saved templates only
	"header":  {Group: "Saved templates only", What: "Reads a header of the request that brought the message, such as X-GitHub-Event; Authorization, cookies and the headers proxies add read as nothing.", Example: `{{ header "X-GitHub-Event" }}`, Varies: true},
	"skip":    {Group: "Saved templates only", What: "Drops the message: nothing is stored or sent, and the sender gets 200 with {\"dropped\":true,\"event\":…} in place of the message (or what the template's reply says: ok, or nothing), so it does not try again.", Example: `{{ if eq .status "resolved" }}{{ skip }}{{ end }}`, Varies: true},
	"auto":    {Group: "Saved templates only", What: "Gives a part of the message as the built-in generic template makes it: what the sender stated in a header or the address (Title, Priority, Tags, Click, ...), else what generic works out from the message's fields with no template written. The parts are title, message, priority, tags, link and sequence_id, so a template can keep the rest and change one.", Example: `{{ auto "title" }}`, Varies: true},
	"shorten": {Group: "Saved templates only", What: "Shortens text to at most N characters, with the number first: a longer text keeps its first N-1 and ends with …. It counts characters, not bytes, so it never cuts an accented letter or an emoji in half.", Example: `{{ shorten 8 .title }}`},
	"event":   {Group: "Saved templates only", What: "Gives the id of the event the template's event field worked out, such as push, so the title and message can depend on it.", Example: `{{ if eq event "push" }}New commits{{ end }}`, Varies: true},
}

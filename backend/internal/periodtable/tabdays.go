package periodtable

// dayPicker is a tab whose week rows list only some of their days (the
// Greutate tab: the weighing days, M6 Q4). showDay tells whether a day of the
// view's scope gets a day row; a week with none gets one day row dated its
// last day, with no cells and noDayReasons. A tab that doesn't implement it
// lists every day.
type dayPicker interface {
	showDay(d ScopeDay) bool
	noDayReasons() map[string]string
}

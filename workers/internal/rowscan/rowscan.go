// Package rowscan lets the d1 driver scan a column of workers.Rows
// straight into a database/sql destination, without boxing the value.
package rowscan

// Column copies column i of the current row of rows (a *workers.Rows)
// into dest when the type of dest and the value match a case that
// database/sql would assign unchanged: an integer into *int64 or *int, an
// integer 0 or 1 into *bool, a float into *float64, text into *string. It
// reports false for every other case, and the caller converts the value as
// database/sql does. Package workers sets it.
var Column func(rows any, i int, dest any) bool

package main

import (
	"fmt"
	"reflect"
	"time"
)

type pkgTime time.Time

type inner struct{ a, b int }
type wrapped inner

func main() {
	type localTime time.Time
	tt := reflect.TypeOf(time.Time{})
	t0 := time.Unix(1700000000, 5)
	for _, v := range []any{pkgTime(t0), localTime(t0)} {
		rv := reflect.ValueOf(v)
		fmt.Println(rv.Type(), rv.CanConvert(tt), rv.Type().ConvertibleTo(tt))
		if rv.CanConvert(tt) {
			fmt.Println(rv.Convert(tt).Interface().(time.Time).Equal(t0))
		}
	}
	w := reflect.ValueOf(wrapped{1, 2})
	fmt.Println(w.Type().ConvertibleTo(reflect.TypeOf(inner{})))
	fmt.Println(reflect.TypeOf(pkgTime{}).ConvertibleTo(tt), reflect.TypeOf(localTime{}).ConvertibleTo(tt))
}

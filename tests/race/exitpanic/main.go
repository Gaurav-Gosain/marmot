// Command exitpanic panics. Under -race the program exited 0 in place of 2.
package main

func main() {
	panic("boom")
}

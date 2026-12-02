// An unbuffered send hands its value to the receiver before the sender goes
// on. main prints "sending" before it starts the receiver: printed after
// the go statement, the two first lines raced (gc printed "recv start" first
// in 4 of 300 runs on 8 Ps).
package main

func main() {
	c := make(chan int)
	done := make(chan bool)
	println("sending")
	go func() {
		println("recv start")
		v := <-c
		println("received", v)
		done <- true
	}()
	c <- 5
	<-done
	println("end")
}

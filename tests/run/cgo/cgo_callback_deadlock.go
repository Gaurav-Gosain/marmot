package main

/*
#include <pthread.h>
#include <unistd.h>
extern void goDone(int);
static void *worker(void *arg) { usleep(200000); goDone(42); return 0; }
static void start(void) { pthread_t t; pthread_create(&t, 0, worker, 0); pthread_detach(t); }
*/
import "C"
import "fmt"

var ch = make(chan int, 1)

//export goDone
func goDone(v C.int) { ch <- int(v) }

// main waits for a callback from a C thread: not a deadlock.
func main() {
	C.start()
	fmt.Println(<-ch)
}

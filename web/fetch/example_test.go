package fetch_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/web/fetch"
)

// After the import, http.Get uses the page's fetch. A URL without a host
// reads a file of the page's site.
func Example() {
	resp, err := http.Get("/data.json")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	fmt.Println(resp.Status, len(body), err)
}

// An http.Client with a Transport sends its requests with the page's fetch.
// The client's timeout cancels the fetch.
func ExampleTransport() {
	client := &http.Client{Transport: fetch.Transport{}, Timeout: 10 * time.Second}
	resp, err := client.Get("https://example.com/")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()
	fmt.Println(resp.StatusCode, resp.Header.Get("Content-Type"))
}

// A POST with a JSON body. The other site must allow the request with CORS
// headers.
func Example_post() {
	body := strings.NewReader(`{"name": "gopher"}`)
	resp, err := http.Post("https://api.example.com/users", "application/json", body)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()
	fmt.Println(resp.Status)
}

// Canceling the context of a request cancels the fetch.
func Example_cancel() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "/slow", nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Println("canceled:", ctx.Err() != nil)
		return
	}
	resp.Body.Close()
}

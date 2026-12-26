// Command openapi exports the REST contract without starting Saturday or connecting to a database.
package main

import (
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/nbtca/saturday/router"
)

func main() {
	response := httptest.NewRecorder()
	router.SetupRouter().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v3/openapi-3.0.json", nil))
	if response.Code != http.StatusOK {
		panic(response.Code)
	}
	if _, err := response.Body.WriteTo(os.Stdout); err != nil {
		panic(err)
	}
}

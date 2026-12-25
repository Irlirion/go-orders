// End-to-end tests for an isolated Compose stack with .env.example.
package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"github.com/stretchr/testify/require"
)

func TestShop(t *testing.T) {
	if os.Getenv("SHOP_E2E") != "1" {
		t.Skip("set SHOP_E2E=1 for a local demo stack")
	}
	client := &http.Client{Timeout: 12 * time.Second}
	call := func(method, path, token, body string, want int, out any) {
		t.Helper()
		req, err := http.NewRequest(method, "http://127.0.0.1:8080/api/v1/"+path, bytes.NewBufferString(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, want, res.StatusCode, method+" "+path)
		require.NotEmpty(t, res.Header.Get("X-Request-ID"))
		if want >= 400 {
			var problem struct{ Code, Error string }
			require.NoError(t, json.Unmarshal(data, &problem))
			require.NotEmpty(t, problem.Code)
			require.NotEmpty(t, problem.Error)
		}
		if out != nil {
			require.NoError(t, json.Unmarshal(data, out))
		}
	}
	login := func(user string) string {
		var result handler.AccessToken
		call("POST", "auth/login", "", `{"username":"`+user+`","password":"`+user+`-demo"}`, 200, &result)
		require.Equal(t, "Bearer", result.TokenType)
		require.NotEmpty(t, result.AccessToken)
		return result.AccessToken
	}
	call("POST", "auth/login", "", `{"username":"alice","password":"wrong"}`, 401, nil)
	alice, bob := login("alice"), login("bob")
	call("GET", "cart", "", "", 401, nil)
	call("GET", "cart", alice+"x", "", 401, nil)
	call("DELETE", "cart", alice, "", 204, nil)
	call("DELETE", "cart", bob, "", 204, nil)
	var products []handler.Product
	call("GET", "catalog", "", "", 200, &products)
	require.Len(t, products, 3)
	call("GET", "catalog/1", "", "", 200, nil)
	call("GET", "catalog/999", "", "", 404, nil)
	call("PUT", "cart/items/999", alice, `{"quantity":1}`, 404, nil)
	call("PUT", "cart/items/1", alice, `{"quantity":-1}`, 400, nil)
	call("PUT", "cart/items/1", alice, `{"quantity":1,"price":1}`, 400, nil)
	call("PUT", "cart/items/1", alice, `{"quantity":2}`, 204, nil)
	call("PUT", "cart/items/2", alice, `{"quantity":1}`, 204, nil)
	call("PUT", "cart/items/2", alice, `{"quantity":0}`, 204, nil)
	var cart handler.Basket
	call("GET", "cart", alice, "", 200, &cart)
	require.Len(t, cart.Items, 1)
	require.Equal(t, int64(300000), cart.TotalPrice)
	call("GET", "cart", bob, "", 200, &cart)
	require.Empty(t, cart.Items)
	var created order.Order
	call("POST", "cart/checkout", alice, "", 201, &created)
	require.Positive(t, created.ID)
	require.Equal(t, order.StatusNew, created.Status)
	require.Equal(t, int64(300000), created.TotalPrice)
	require.Equal(t, []order.Item{{Name: "Keyboard", Price: 150000, Quantity: 2}}, created.Items)
	call("GET", "cart", alice, "", 200, &cart)
	require.Empty(t, cart.Items)
	call("POST", "cart/checkout", alice, "", 409, nil)
}

func TestConcurrentCheckout(t *testing.T) {
	if os.Getenv("SHOP_E2E") != "1" {
		t.Skip("set SHOP_E2E=1 for a local demo stack")
	}
	client := &http.Client{Timeout: 12 * time.Second}
	const base = "http://127.0.0.1:8080/api/v1/"
	res, err := client.Post(base+"auth/login", "application/json", bytes.NewBufferString(`{"username":"bob","password":"bob-demo"}`))
	require.NoError(t, err)
	defer res.Body.Close()
	var access handler.AccessToken
	require.NoError(t, json.NewDecoder(res.Body).Decode(&access))
	send := func(method, path, body string) (int, error) {
		req, err := http.NewRequest(method, base+path, bytes.NewBufferString(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", "Bearer "+access.AccessToken)
		req.Header.Set("Content-Type", "application/json")
		r, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer r.Body.Close()
		return r.StatusCode, nil
	}
	code, err := send("PUT", "cart/items/1", `{"quantity":1}`)
	require.NoError(t, err)
	require.Equal(t, 204, code)
	type result struct {
		code int
		err  error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			code, err := send("POST", "cart/checkout", "")
			results <- result{code, err}
		}()
	}
	a, b := <-results, <-results
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.ElementsMatch(t, []int{201, 409}, []int{a.code, b.code})
}

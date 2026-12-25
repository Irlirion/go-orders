package handler

import (
	"net/http"
	"strconv"
	"strings"

	"example.com/order-service/internal/auth"
	pb "example.com/order-service/internal/gen/shop/v1"
	"example.com/order-service/internal/rpc"
	"github.com/go-chi/chi/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Shop struct {
	Tokens  *auth.Tokens
	Catalog pb.CatalogClient
	Cart    pb.CartClient
}
type Credentials struct {
	Username string `json:"username" validate:"required"`
	Password string `json:"password" validate:"required"`
}
type AccessToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}
type Quantity struct {
	Quantity *int64 `json:"quantity" validate:"required,min=0,max=1000"`
}
type Product struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Price int64  `json:"price"`
}
type Line struct {
	Product  Product `json:"product"`
	Quantity int64   `json:"quantity"`
}
type Basket struct {
	Items      []Line `json:"items"`
	TotalPrice int64  `json:"total_price"`
}

func (s *Shop) routes(r chi.Router) {
	r.Post("/api/v1/auth/login", s.login)
	r.Get("/api/v1/catalog", s.products)
	r.Get("/api/v1/catalog/{id}", s.product)
	r.Get("/api/v1/cart", s.protected(s.get))
	r.Put("/api/v1/cart/items/{id}", s.protected(s.set))
	r.Delete("/api/v1/cart", s.protected(s.clear))
	r.Post("/api/v1/cart/checkout", s.protected(s.checkout))
}

func (s *Shop) protected(next func(http.ResponseWriter, *http.Request, *pb.Owner)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fields := strings.Fields(r.Header.Get("Authorization"))
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") {
			if user, err := s.Tokens.Verify(fields[1]); err == nil {
				next(w, r, &pb.Owner{UserId: user})
				return
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, 401, errorResponse{"valid bearer token required", "UNAUTHORIZED"})
	}
}

func shopError(w http.ResponseWriter, err error) {
	switch status.Code(err) {
	case codes.NotFound:
		writeJSON(w, 404, errorResponse{"product not found", "PRODUCT_NOT_FOUND"})
	case codes.InvalidArgument:
		writeJSON(w, 400, errorResponse{"invalid cart item", "INVALID_ITEM"})
	case codes.FailedPrecondition:
		writeJSON(w, 409, errorResponse{"cart is empty", "EMPTY_CART"})
	case codes.Unavailable, codes.DeadlineExceeded:
		writeJSON(w, 503, errorResponse{"service unavailable", "UNAVAILABLE"})
	default:
		writeJSON(w, 500, internalError)
	}
}

func productID(w http.ResponseWriter, r *http.Request) int64 {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		writeJSON(w, 400, errorResponse{"invalid product ID", "INVALID_ID"})
		return 0
	}
	return id
}

func product(p *pb.Product) Product { return Product{p.Id, p.Name, p.Price} }

// @Summary Get a 15-minute cart token
// @Accept json
// @Produce json
// @Param input body Credentials true "Demo credentials"
// @Success 200 {object} AccessToken
// @Failure 400,401 {object} errorResponse
// @Router /api/v1/auth/login [post]
func (s *Shop) login(w http.ResponseWriter, r *http.Request) {
	var in Credentials
	if !decode(w, r, &in) {
		return
	}
	token, err := s.Tokens.Login(in.Username, in.Password)
	if err != nil {
		writeJSON(w, 401, errorResponse{"invalid credentials", "UNAUTHORIZED"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, AccessToken{token, "Bearer", int(auth.Lifetime.Seconds())})
}

// @Summary List catalog products
// @Produce json
// @Success 200 {array} Product
// @Failure 500,503 {object} errorResponse
// @Router /api/v1/catalog [get]
func (s *Shop) products(w http.ResponseWriter, r *http.Request) {
	result, err := s.Catalog.List(r.Context(), &emptypb.Empty{})
	if err != nil {
		shopError(w, err)
		return
	}
	out := make([]Product, len(result.Products))
	for i, p := range result.Products {
		out[i] = product(p)
	}
	writeJSON(w, 200, out)
}

// @Summary Get a product
// @Produce json
// @Param id path int64 true "Product ID" minimum(1)
// @Success 200 {object} Product
// @Failure 400,404,500,503 {object} errorResponse
// @Router /api/v1/catalog/{id} [get]
func (s *Shop) product(w http.ResponseWriter, r *http.Request) {
	id := productID(w, r)
	if id == 0 {
		return
	}
	result, err := s.Catalog.Get(r.Context(), &pb.ProductID{Id: id})
	if err != nil {
		shopError(w, err)
		return
	}
	writeJSON(w, 200, product(result))
}

// @Summary Read my cart at current catalog prices
// @Security Bearer
// @Produce json
// @Success 200 {object} Basket
// @Failure 401,404,500,503 {object} errorResponse
// @Router /api/v1/cart [get]
func (s *Shop) get(w http.ResponseWriter, r *http.Request, owner *pb.Owner) {
	b, err := s.Cart.Get(r.Context(), owner)
	if err != nil {
		shopError(w, err)
		return
	}
	out := Basket{Items: make([]Line, len(b.Items)), TotalPrice: b.TotalPrice}
	for i, line := range b.Items {
		out.Items[i] = Line{product(line.Product), line.Quantity}
	}
	writeJSON(w, 200, out)
}

// @Summary Set quantity (0 removes the product)
// @Security Bearer
// @Accept json
// @Produce json
// @Param id path int64 true "Product ID" minimum(1)
// @Param input body Quantity true "Absolute quantity from 0 to 1000"
// @Success 204 "Saved"
// @Failure 400,401,404,500,503 {object} errorResponse
// @Router /api/v1/cart/items/{id} [put]
func (s *Shop) set(w http.ResponseWriter, r *http.Request, owner *pb.Owner) {
	id := productID(w, r)
	if id == 0 {
		return
	}
	var input Quantity
	if !decode(w, r, &input) {
		return
	}
	if input.Quantity == nil {
		writeJSON(w, 400, errorResponse{"quantity required", "INVALID_ITEM"})
		return
	}
	_, err := s.Cart.SetItem(r.Context(), &pb.SetQuantity{UserId: owner.UserId, ProductId: id, Quantity: *input.Quantity})
	if err != nil {
		shopError(w, err)
		return
	}
	w.WriteHeader(204)
}

// @Summary Clear my cart
// @Security Bearer
// @Produce json
// @Success 204 "Cleared"
// @Failure 401,500,503 {object} errorResponse
// @Router /api/v1/cart [delete]
func (s *Shop) clear(w http.ResponseWriter, r *http.Request, owner *pb.Owner) {
	_, err := s.Cart.Clear(r.Context(), owner)
	if err != nil {
		shopError(w, err)
		return
	}
	w.WriteHeader(204)
}

// @Summary Create an order from my cart and clear it
// @Security Bearer
// @Produce json
// @Success 201 {object} order.Order
// @Failure 400,401,404,409,500,503 {object} errorResponse
// @Router /api/v1/cart/checkout [post]
func (s *Shop) checkout(w http.ResponseWriter, r *http.Request, owner *pb.Owner) {
	result, err := s.Cart.Checkout(r.Context(), owner)
	if err != nil {
		shopError(w, err)
		return
	}
	writeJSON(w, 201, rpc.Decode(result))
}

package cart

// WithDiscount takes a percent off the sum of the items.
func WithDiscount(items []Item, percent int) int {
	return Sum(items) * (100 - percent) / 100
}

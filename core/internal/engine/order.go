package engine

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Fractional order keys (KyNotes-server web/src/order.ts): base-36 fractions compared as strings.
const (
	orderDigits = "0123456789abcdefghijklmnopqrstuvwxyz"
	maxOrderKey = 512
)

var (
	orderKey = regexp.MustCompile(`^[0-9a-z]*[1-9a-z]$`)
	errOrder = errors.New("order keys out of order")
)

// keyBetween returns a key strictly between before and after; "" is an open end.
func keyBetween(before, after string) (string, error) {
	if after != "" && before >= after {
		return "", errOrder
	}
	out, bounded := "", after != ""
	for i := 0; ; i++ {
		low, high := 0, len(orderDigits)
		if i < len(before) {
			low = strings.IndexByte(orderDigits, before[i])
		}
		if bounded {
			if i >= len(after) {
				return "", errOrder
			}
			high = strings.IndexByte(orderDigits, after[i])
		}
		if low < 0 || high < 0 {
			return "", errOrder
		}
		if low == high {
			out += orderDigits[low : low+1]
			continue
		}
		pick := (low + high) / 2
		if before != "" && after == "" {
			pick = low + 1
		} else if before == "" && after != "" {
			pick = high - 1
		}
		if pick > low && pick < high {
			if out += orderDigits[pick : pick+1]; len(out) > maxOrderKey {
				return "", errOrder
			}
			return out, nil
		}
		if len(out) > maxOrderKey {
			return "", errOrder
		}
		out += orderDigits[low : low+1]
		bounded = false
	}
}

func compareItems(a, b *Item) int {
	if a.Order != "" && b.Order != "" && a.Order != b.Order {
		return strings.Compare(a.Order, b.Order)
	}
	if (a.Order != "") != (b.Order != "") {
		if a.Order != "" {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.ID, b.ID)
}

func endOrder(list []*Item) string {
	last := ""
	for _, i := range list {
		last = max(last, i.Order)
	}
	k, err := keyBetween(last, "")
	if err != nil {
		return "" // unordered items sort last
	}
	return k
}

// reorder returns the order keys that put moved at index of list, its position once removed
// (web/src/pages.ts reorder): one write, or a renumbering when neighbours leave no room.
func reorder(list []*Item, moved string, index int) (map[string]string, error) {
	rest := slices.DeleteFunc(slices.Clone(list), func(i *Item) bool { return i.ID == moved })
	at := min(max(index, 0), len(rest))
	if !slices.ContainsFunc(rest, func(i *Item) bool { return i.Order == "" }) {
		before, after := "", ""
		if at > 0 {
			before = rest[at-1].Order
		}
		if at < len(rest) {
			after = rest[at].Order
		}
		if k, err := keyBetween(before, after); err == nil {
			return map[string]string{moved: k}, nil
		}
	}
	out, last := map[string]string{}, ""
	ids := make([]string, 0, len(rest)+1)
	for _, i := range rest {
		ids = append(ids, i.ID)
	}
	for _, id := range slices.Insert(ids, at, moved) {
		k, err := keyBetween(last, "")
		if err != nil {
			return nil, err
		}
		out[id], last = k, k
	}
	return out, nil
}

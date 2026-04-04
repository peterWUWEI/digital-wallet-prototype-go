package v1

import (
	"strconv"
	"strings"
	"time"

	"digital-wallet-prototype-go/internal/transaction"

	"github.com/gin-gonic/gin"
)

var allowedTxTypes = map[string]struct{}{
	"DEPOSIT":    {},
	"WITHDRAWAL": {},
}

func parseTransactionListQuery(c *gin.Context) (filters transaction.ListFilters, page, pageSize int, errMsg string) {
	page = 1
	pageSize = 10

	if s := strings.TrimSpace(c.Query("page")); s != "" {
		p, err := strconv.Atoi(s)
		if err != nil || p < 1 {
			return transaction.ListFilters{}, 0, 0, "invalid page; must be a positive integer"
		}
		page = p
	}
	if s := strings.TrimSpace(c.Query("page_size")); s != "" {
		ps, err := strconv.Atoi(s)
		if err != nil || ps < 1 || ps > 100 {
			return transaction.ListFilters{}, 0, 0, "invalid page_size; must be between 1 and 100"
		}
		pageSize = ps
	}

	if raw := strings.TrimSpace(c.Query("type")); raw != "" {
		u := strings.ToUpper(raw)
		if _, ok := allowedTxTypes[u]; !ok {
			return transaction.ListFilters{}, 0, 0, "invalid type; use DEPOSIT or WITHDRAWAL"
		}
		filters.Type = u
	}

	if s := strings.TrimSpace(c.Query("created_from")); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return transaction.ListFilters{}, 0, 0, "invalid created_from; use RFC3339 datetime"
		}
		filters.CreatedFrom = &t
	}
	if s := strings.TrimSpace(c.Query("created_to")); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return transaction.ListFilters{}, 0, 0, "invalid created_to; use RFC3339 datetime"
		}
		filters.CreatedTo = &t
	}
	if filters.CreatedFrom != nil && filters.CreatedTo != nil && filters.CreatedTo.Before(*filters.CreatedFrom) {
		return transaction.ListFilters{}, 0, 0, "created_to must be on or after created_from"
	}

	if _, ok := c.GetQuery("min_amount_cents"); ok {
		n, err := strconv.ParseInt(strings.TrimSpace(c.Query("min_amount_cents")), 10, 64)
		if err != nil {
			return transaction.ListFilters{}, 0, 0, "invalid min_amount_cents"
		}
		filters.MinAmountCents = &n
	}
	if _, ok := c.GetQuery("max_amount_cents"); ok {
		n, err := strconv.ParseInt(strings.TrimSpace(c.Query("max_amount_cents")), 10, 64)
		if err != nil {
			return transaction.ListFilters{}, 0, 0, "invalid max_amount_cents"
		}
		filters.MaxAmountCents = &n
	}
	if filters.MinAmountCents != nil && filters.MaxAmountCents != nil && *filters.MinAmountCents > *filters.MaxAmountCents {
		return transaction.ListFilters{}, 0, 0, "min_amount_cents cannot exceed max_amount_cents"
	}

	return filters, page, pageSize, ""
}

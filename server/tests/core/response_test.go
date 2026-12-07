package core_test

import (
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
)

func TestPageQueryNormalize(t *testing.T) {
	cases := []struct {
		in       core.PageQuery
		wantPage int
		wantSize int
	}{
		{core.PageQuery{}, 1, 20},
		{core.PageQuery{Page: -1, PageSize: 0}, 1, 20},
		{core.PageQuery{Page: 3, PageSize: 500}, 3, 100},
		{core.PageQuery{Page: 2, PageSize: 10}, 2, 10},
	}
	for _, c := range cases {
		q := c.in
		q.Normalize()
		if q.Page != c.wantPage || q.PageSize != c.wantSize {
			t.Fatalf("normalize(%+v) = %d/%d, want %d/%d", c.in, q.Page, q.PageSize, c.wantPage, c.wantSize)
		}
	}
}

func TestAsAppError(t *testing.T) {
	err := core.BadRequest("bad")
	appErr := core.AsAppError(err)
	if appErr.Code != core.CodeBadRequest {
		t.Fatalf("unexpected code %d", appErr.Code)
	}
	if got := core.AsAppError(nil); got != nil {
		t.Fatalf("nil should map to nil, got %v", got)
	}
	wrapped := core.AsAppError(core.NotFound("x"))
	if wrapped.Code != core.CodeNotFound {
		t.Fatalf("unexpected code %d", wrapped.Code)
	}
}

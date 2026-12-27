package sdk

import (
	"testing"
)

func TestPagingRequest_IsPage(t *testing.T) {
	testcases := []struct {
		desc   string
		paging PagingRequest
		want   bool
	}{
		{
			desc: "good",
			paging: PagingRequest{
				PageNo:   1,
				PageSize: 20,
			},
			want: true,
		},
		{
			desc: "bad",
			want: false,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.desc, func(t *testing.T) {
			actual := tc.paging.IsPage()
			if actual != tc.want {
				t.Errorf("got %v, want %v", actual, tc.want)
			}
		})
	}
}

func TestPagingRequest_GetPageNo(t *testing.T) {
	testcases := []struct {
		desc   string
		paging PagingRequest
		want   int
	}{
		{
			desc: "normal",
			paging: PagingRequest{
				PageNo:   1,
				PageSize: 20,
			},
			want: 1,
		},
		{
			desc: "min",
			want: 1,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.desc, func(t *testing.T) {
			actual := tc.paging.GetPageNo()
			if actual != tc.want {
				t.Errorf("got %v, want %v", actual, tc.want)
			}
		})
	}
}

func TestPagingRequest_GetPageSize(t *testing.T) {
	testcases := []struct {
		desc   string
		paging PagingRequest
		want   int
	}{
		{
			desc: "normal",
			paging: PagingRequest{
				PageNo:   1,
				PageSize: 10,
			},
			want: 10,
		},
		{
			desc: "min",
			want: 20,
		},
		{
			desc: "max",
			paging: PagingRequest{
				PageSize: 200,
			},
			want: 200,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.desc, func(t *testing.T) {
			actual := tc.paging.GetPageSize()
			if actual != tc.want {
				t.Errorf("got %v, want %v", actual, tc.want)
			}
		})
	}
}

func TestPagingRequest_Offset(t *testing.T) {
	paging := PagingRequest{}
	actual := paging.Offset()
	if actual != 0 {
		t.Errorf("got %v, want %v", actual, 0)
	}
}

func TestPagingRequest_Limit(t *testing.T) {
	paging := PagingRequest{}
	actual := paging.Limit()
	if actual != 20 {
		t.Errorf("got %v, want %v", actual, 20)
	}
}

func TestPagingRequest_IsOrder(t *testing.T) {
	testcases := []struct {
		desc   string
		paging PagingRequest
		want   bool
	}{
		{
			desc: "good",
			paging: PagingRequest{
				OrderBy: "name",
			},
			want: true,
		},
		{
			desc: "bad",
			want: false,
		},
	}

	for _, tc := range testcases {
		t.Run(tc.desc, func(t *testing.T) {
			actual := tc.paging.IsOrder()
			if actual != tc.want {
				t.Errorf("got %v, want %v", actual, tc.want)
			}
		})
	}
}

func TestPagingRequest_GetOrder(t *testing.T) {
	testcases := []struct {
		desc   string
		paging PagingRequest
		want   string
	}{
		{
			desc: "default",
			want: "desc",
		},
		{
			desc: "asc",
			paging: PagingRequest{
				Order: OrderASC,
			},
			want: "asc",
		},
	}

	for _, tc := range testcases {
		t.Run(tc.desc, func(t *testing.T) {
			actual := tc.paging.GetOrder()
			if actual != tc.want {
				t.Errorf("got %v, want %v", actual, tc.want)
			}
		})
	}
}

func TestPagingRequest_DBOrder(t *testing.T) {
	paging := PagingRequest{
		Order:   OrderDESC,
		OrderBy: "created_at",
	}
	actual := paging.DBOrder()
	if actual != "created_at desc" {
		t.Errorf("got %v, want %v", actual, "created_at desc")
	}
}

package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func insertUsersForPaginationTest(t *testing.T, total int) {
	t.Helper()
	for id := 1; id <= total; id++ {
		user := &User{
			Id:          id,
			Username:    fmt.Sprintf("user%02d", id),
			Password:    "password123",
			DisplayName: fmt.Sprintf("User %02d", id),
			Email:       fmt.Sprintf("user%02d@example.com", id),
			Role:        common.RoleCommonUser,
			Status:      common.UserStatusEnabled,
			Group:       "default",
			AffCode:     fmt.Sprintf("aff%02d", id),
		}
		require.NoError(t, DB.Create(user).Error)
	}
}

func collectUserIDs(users []*User) []int {
	ids := make([]int, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.Id)
	}
	return ids
}

func TestGetAllUsersSortsBeforePagination(t *testing.T) {
	truncateTables(t)
	insertUsersForPaginationTest(t, 42)

	pageOne, total, err := GetAllUsers(&common.PageInfo{Page: 1, PageSize: 20}, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Equal(t, int64(42), total)
	assert.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, collectUserIDs(pageOne))

	pageTwo, total, err := GetAllUsers(&common.PageInfo{Page: 2, PageSize: 20}, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Equal(t, int64(42), total)
	assert.Equal(t, []int{21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40}, collectUserIDs(pageTwo))

	pageThree, total, err := GetAllUsers(&common.PageInfo{Page: 3, PageSize: 20}, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Equal(t, int64(42), total)
	assert.Equal(t, []int{41, 42}, collectUserIDs(pageThree))
}

func TestSearchUsersSortsBeforePagination(t *testing.T) {
	truncateTables(t)
	insertUsersForPaginationTest(t, 42)

	users, total, err := SearchUsers("user", "", "", "", nil, nil, 20, 20, NewUserSortOptions("id", "asc"))
	require.NoError(t, err)
	assert.Equal(t, int64(42), total)
	assert.Equal(t, []int{21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40}, collectUserIDs(users))
}

func TestSearchUsersFiltersGroupAndRemarkBySubstring(t *testing.T) {
	truncateTables(t)
	fixtures := []struct {
		group  string
		remark string
	}{
		{group: "group_vip14", remark: "华东大客户A"},
		{group: "group_vip145", remark: "华南渠道"},
		{group: "groupXvip14", remark: "测试账号"},
		{group: "default", remark: "华东试用"},
		{group: "vip2", remark: "100%返利"},
	}
	for i, fixture := range fixtures {
		user := &User{
			Id:       i + 1,
			Username: fmt.Sprintf("filter%02d", i+1),
			Password: "password123",
			Role:     common.RoleCommonUser,
			Status:   common.UserStatusEnabled,
			Group:    fixture.group,
			Remark:   fixture.remark,
			AffCode:  fmt.Sprintf("faff%02d", i+1),
		}
		require.NoError(t, DB.Create(user).Error)
	}

	cases := []struct {
		name    string
		keyword string
		group   string
		remark  string
		want    []int
	}{
		{name: "group substring", group: "vip14", want: []int{1, 2, 3}},
		{name: "group underscore is literal", group: "p_vip", want: []int{1, 2}},
		{name: "remark substring", remark: "华东", want: []int{1, 4}},
		{name: "remark percent is literal", remark: "0%", want: []int{5}},
		{name: "group and remark combined", group: "vip14", remark: "华东", want: []int{1}},
		{name: "keyword combined with group", keyword: "filter02", group: "vip14", want: []int{2}},
		{name: "no match", group: "vip99", want: []int{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			users, total, err := SearchUsers(tc.keyword, tc.group, tc.remark, "", nil, nil, 0, 20, NewUserSortOptions("id", "asc"))
			require.NoError(t, err)
			assert.Equal(t, int64(len(tc.want)), total)
			assert.Equal(t, tc.want, collectUserIDs(users))
		})
	}
}

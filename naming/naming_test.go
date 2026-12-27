package naming

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const name1 = "workspaces/default/modelstores/default/models/detect"
const name2 = "workspaces/default/computes/a100"
const name3 = "workspaces/default/devicehubs/default/devices/default/modules/1"
const name4 = "xxs/aa/yys/yy"
const name5 = "workspaces/default/projects/default/datasources/default/tables/default"

func TestNew(t *testing.T) {
	testCases := []struct {
		desc string
		n    Naming
		want *Naming
	}{
		{
			desc: "full",
			n: Naming{
				ObjectName:  name1,
				ObjectType:  "type1",
				ParentName:  "parent",
				ParentType:  "type2",
				WorkspaceID: "1",
			},
			want: &Naming{
				ObjectName:  name1,
				ObjectType:  "type1",
				ParentName:  "parent",
				ParentType:  "type2",
				WorkspaceID: "1",
			},
		},
		{
			desc: "objectName1",
			n:    Naming{ObjectName: name1},
			want: &Naming{
				ObjectName:  name1,
				ObjectType:  "model",
				ParentName:  "workspaces/default/modelstores/default",
				ParentType:  "modelstore",
				WorkspaceID: "default",
			},
		},
		{
			desc: "objectName2",
			n:    Naming{ObjectName: name2},
			want: &Naming{
				ObjectName:  name2,
				ObjectType:  "compute",
				ParentName:  "workspaces/default",
				ParentType:  "workspace",
				WorkspaceID: "default",
			},
		},
		{
			desc: "objectName3",
			n:    Naming{ObjectName: name3},
			want: &Naming{
				ObjectName:  name3,
				ObjectType:  "module",
				ParentName:  "workspaces/default/devicehubs/default/devices/default",
				ParentType:  "device",
				WorkspaceID: "default",
			},
		},
		{
			desc: "artifactName",
			n:    Naming{ObjectName: name1 + "/versions/1"},
			want: &Naming{
				ObjectName:  name1 + "/versions/1",
				ObjectType:  "model",
				ParentName:  "workspaces/default/modelstores/default",
				ParentType:  "modelstore",
				WorkspaceID: "default",
			},
		},
		{
			desc: "invalid",
			n:    Naming{ObjectName: "test"},
			want: &Naming{ObjectName: "test"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			require.Equal(t, tc.want, New(tc.n))
		})
	}
}

func TestNewByObjectName(t *testing.T) {
	testCases := []struct {
		desc string
		n    string
		want *Naming
	}{
		{
			desc: "objectName1",
			n:    name1,
			want: &Naming{
				ObjectName:  name1,
				ObjectType:  "model",
				ParentName:  "workspaces/default/modelstores/default",
				ParentType:  "modelstore",
				WorkspaceID: "default",
			},
		},
		{
			desc: "objectName2",
			n:    name2,
			want: &Naming{
				ObjectName:  name2,
				ObjectType:  "compute",
				ParentName:  "workspaces/default",
				ParentType:  "workspace",
				WorkspaceID: "default",
			},
		},
		{
			desc: "objectName3",
			n:    name3,
			want: &Naming{
				ObjectName:  name3,
				ObjectType:  "module",
				ParentName:  "workspaces/default/devicehubs/default/devices/default",
				ParentType:  "device",
				WorkspaceID: "default",
			},
		},
		{
			desc: "objectName4",
			n:    name4,
			want: &Naming{
				ObjectName:  name4,
				ObjectType:  "yy",
				ParentName:  "xxs/aa",
				ParentType:  "xx",
				WorkspaceID: "aa",
			},
		},
		{
			desc: "objectName5",
			n:    name5,
			want: &Naming{
				ObjectName:  name5,
				ObjectType:  "table",
				ParentName:  "workspaces/default/projects/default/datasources/default",
				ParentType:  "datasource",
				WorkspaceID: "default",
			},
		},
		{
			desc: "invalid",
			n:    "test",
			want: &Naming{ObjectName: "test"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			require.Equal(t, tc.want, NewByObjectName(tc.n))
		})
	}
}

func TestCheck(t *testing.T) {
	testCases := []struct {
		desc    string
		n       string
		success bool
	}{
		{
			desc:    "objectName1",
			n:       name1,
			success: true,
		},
		{
			desc:    "objectName2",
			n:       name2,
			success: true,
		},
		{
			desc:    "objectName3",
			n:       name3,
			success: true,
		},
		{
			desc:    "invalid",
			n:       "test",
			success: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			require.Equal(t, tc.success, Check(tc.n) == nil)
		})
	}
}

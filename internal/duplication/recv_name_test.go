// Coverage for the receiver-name normaliser: pointers, generic forms and
// the defensive fallback all feed the report's function key.
package duplication

import (
	"go/ast"
	"go/token"
	"testing"
)

func TestRecvNameVariants(t *testing.T) {
	cases := []struct {
		name string
		expr ast.Expr
		want string
	}{
		{"ident", ast.NewIdent("Server"), "Server"},
		{"pointer", &ast.StarExpr{X: ast.NewIdent("Server")}, "Server"},
		{"generic", &ast.IndexExpr{X: ast.NewIdent("Server"), Index: ast.NewIdent("T")}, "Server"},
		{"generic list", &ast.IndexListExpr{X: ast.NewIdent("Server"), Indices: []ast.Expr{ast.NewIdent("T")}}, "Server"},
		{"fallback", &ast.BasicLit{Kind: token.INT, Value: "1"}, "recv"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := recvName(tc.expr); got != tc.want {
				t.Fatalf("recvName = %q, want %q", got, tc.want)
			}
		})
	}
}

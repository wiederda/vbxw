package vbxhtml

import (
	"fmt"
	"strings"

	"vbx-core/ast"
	"vbx-core/token"
)

// secureViolation beschreibt eine unerlaubte Ausgabe eines geschützten Werts.
// Der Wert selbst ist niemals Bestandteil der Meldung.
type secureViolation struct {
	line     int
	function string
}

func (v secureViolation) Error() string {
	return fmt.Sprintf("Zeile %d: %s erhält einen als vertraulich gekennzeichneten Wert. "+
		"Vertrauliche Werte dürfen nicht an den Browser oder in Protokolle ausgegeben werden.",
		v.line, v.function)
}

// secureAnalyzer verfolgt den Datenfluss geschützter Werte im AST. Die Analyse
// ist bewusst konservativ: Ein Wert, der aus einem geschützten Ausdruck
// entsteht, bleibt geschützt.
type secureAnalyzer struct {
	protected map[string]bool
	funcs     map[string]*ast.FuncNode
	subs      map[string]*ast.SubNode
	returns   map[string]bool
	params    map[string]map[int]bool

	inFunc  string
	check   bool
	changed bool

	violations []secureViolation
}

func newSecureAnalyzer(roots []string) *secureAnalyzer {
	a := &secureAnalyzer{
		protected: make(map[string]bool),
		funcs:     make(map[string]*ast.FuncNode),
		subs:      make(map[string]*ast.SubNode),
		returns:   make(map[string]bool),
		params:    make(map[string]map[int]bool),
	}
	for _, root := range roots {
		a.protect(root)
	}
	return a
}

// secureAnalyzeAndTransform führt die Datenflussanalyse aus, markiert die
// Zuweisungen geschützter Variablen zur Laufzeit und prüft anschließend die
// Ausgabesenken.
func secureAnalyzeAndTransform(stmts []ast.Stmt, roots []string) error {
	if len(roots) == 0 {
		return nil
	}
	analyzer := newSecureAnalyzer(roots)
	analyzer.collectFunctions(stmts)
	analyzer.analyze(stmts)
	transformSecureStatements(stmts, analyzer.protected)

	analyzer.check = true
	analyzer.violations = nil
	analyzer.stmts(stmts)
	if len(analyzer.violations) > 0 {
		return analyzer.violations[0]
	}
	return nil
}

func (a *secureAnalyzer) collectFunctions(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		switch n := stmt.(type) {
		case *ast.FuncNode:
			a.funcs[n.Name] = n
		case *ast.SubNode:
			a.subs[n.Name] = n
		}
	}
}

// analyze wiederholt die Datenflussanalyse, bis sich die Schutzmengen nicht
// mehr ändern. Die Zahl der Durchläufe ist durch die Zahl der Variablen und
// Parameter begrenzt; die Obergrenze ist ein Sicherheitsnetz.
func (a *secureAnalyzer) analyze(stmts []ast.Stmt) {
	for pass := 0; pass < 100; pass++ {
		a.changed = false
		a.stmts(stmts)
		if !a.changed {
			return
		}
	}
}

func (a *secureAnalyzer) protect(name string) {
	base := secureBaseName(name)
	if base == "" || a.protected[base] {
		return
	}
	a.protected[base] = true
	a.changed = true
}

func (a *secureAnalyzer) markReturn(name string) {
	if name == "" || a.returns[name] {
		return
	}
	a.returns[name] = true
	a.changed = true
}

func (a *secureAnalyzer) markParam(name string, index int) {
	if name == "" {
		return
	}
	set := a.params[name]
	if set == nil {
		set = make(map[int]bool)
		a.params[name] = set
	}
	if set[index] {
		return
	}
	set[index] = true
	a.changed = true
}

func (a *secureAnalyzer) isProtectedName(name string) bool {
	return a.protected[secureBaseName(name)]
}

func (a *secureAnalyzer) stmts(list []ast.Stmt) {
	for _, stmt := range list {
		a.stmt(stmt)
	}
}

func (a *secureAnalyzer) stmt(stmt ast.Stmt) {
	switch n := stmt.(type) {
	case *ast.AssignNode:
		if a.expr(n.Value) {
			a.protect(n.Name)
		}
	case *ast.ArrayAssignNode:
		a.expr(n.Index)
		if n.Index2 != nil {
			a.expr(n.Index2)
		}
		if a.expr(n.Value) {
			a.protect(n.Name)
		}
	case *ast.CompoundAssignNode:
		left := a.expr(n.Left)
		right := a.expr(n.Right)
		if left || right {
			if name, ok := secureExprName(n.Left); ok {
				a.protect(name)
			}
		}
	case *ast.PublicNode:
		if a.expr(n.Value) {
			a.protect(n.Name)
		}
	case *ast.PrintNode:
		tainted := a.expr(n.Value)
		if n.Color != nil {
			a.expr(n.Color)
		}
		if a.check && tainted {
			a.addViolation(n.Line, "Print")
		}
	case *ast.IfNode:
		for _, branch := range n.Branches {
			a.expr(branch.Cond)
			a.stmts(branch.Body)
		}
		a.stmts(n.Else)
	case *ast.SelectNode:
		a.expr(n.Expression)
		for _, branch := range n.Cases {
			for _, condition := range branch.Conditions {
				a.expr(condition)
			}
			a.stmts(branch.Body)
		}
		a.stmts(n.Default)
	case *ast.ForNode:
		tainted := a.expr(n.Start) || a.expr(n.End)
		if tainted {
			a.protect(n.VarName)
		}
		a.stmts(n.Body)
	case *ast.ForEachNode:
		if a.expr(n.Iterable) {
			a.protect(n.KeyVar)
			if n.ValVar != "" {
				a.protect(n.ValVar)
			}
		}
		a.stmts(n.Body)
	case *ast.WhileNode:
		a.expr(n.Condition)
		a.stmts(n.Body)
	case *ast.DoLoopNode:
		if n.Condition != nil {
			a.expr(n.Condition)
		}
		a.stmts(n.Body)
	case *ast.SubNode:
		a.functionBody(n.Name, n.Params, n.Body)
	case *ast.FuncNode:
		a.functionBody(n.Name, n.Params, n.Body)
	case *ast.CallNode:
		a.call(n.Name, n.Args, n.Line)
	case *ast.ReturnNode:
		if a.expr(n.Value) {
			a.markReturn(a.inFunc)
		}
	case *ast.TryNode:
		a.stmts(n.TryBody)
		if n.HasCatch {
			a.stmts(n.CatchBody)
		}
		if n.HasFinally {
			a.stmts(n.FinallyBody)
		}
	case *ast.MultiStmtNode:
		a.stmts(n.Stmts)
	}
}

func (a *secureAnalyzer) functionBody(name string, params []ast.ParamDef, body []ast.Stmt) {
	previous := a.inFunc
	a.inFunc = name
	if set := a.params[name]; set != nil {
		for index, param := range params {
			if set[index] {
				a.protect(param.Name)
			}
		}
	}
	a.stmts(body)
	a.inFunc = previous
}

func (a *secureAnalyzer) expr(expr ast.Expr) bool {
	switch n := expr.(type) {
	case nil:
		return false
	case *ast.StringNode, *ast.NumberNode, *ast.BoolNode, *ast.NullNode:
		return false
	case *ast.VarNode:
		return a.isProtectedName(n.Name)
	case *ast.CallExprNode:
		return a.call(n.Name, n.Args, n.Line)
	case *ast.UnaryOpNode:
		tainted := a.expr(n.Right)
		if n.Op == token.NOT {
			return false
		}
		return tainted
	case *ast.BinOpNode:
		left := a.expr(n.Left)
		right := a.expr(n.Right)
		switch n.Op {
		case token.EQ, token.NEQ, token.LT, token.LE, token.GT, token.GE, token.AND, token.OR:
			return false
		}
		return left || right
	case *ast.MapIndexNode:
		return a.expr(n.Base) || a.expr(n.Key)
	case *ast.ArrayLiteralNode:
		tainted := false
		for _, element := range n.Elements {
			if a.expr(element) {
				tainted = true
			}
		}
		return tainted
	case *ast.RangeNode:
		a.expr(n.Low)
		a.expr(n.High)
		return false
	case *ast.IsNode:
		a.expr(n.Value)
		return false
	}
	return false
}

func (a *secureAnalyzer) call(name string, args []ast.Expr, line int) bool {
	taintedArgs := make([]bool, len(args))
	anyTainted := false
	for index, arg := range args {
		taintedArgs[index] = a.expr(arg)
		if taintedArgs[index] {
			anyTainted = true
		}
	}

	if fn, ok := a.funcs[name]; ok {
		for index := range fn.Params {
			if index < len(taintedArgs) && taintedArgs[index] {
				a.markParam(name, index)
			}
		}
		return a.returns[name]
	}
	if sub, ok := a.subs[name]; ok {
		for index := range sub.Params {
			if index < len(taintedArgs) && taintedArgs[index] {
				a.markParam(name, index)
			}
		}
		return false
	}
	if a.isProtectedName(name) {
		return true
	}

	key := strings.ToLower(name)
	if secureAllowedFunction(key) {
		return false
	}
	if secureOutputSink(key) {
		if a.check && anyTainted {
			a.addViolation(line, name)
		}
		return anyTainted
	}

	if anyTainted {
		// Container und globale Speicher werden konservativ mitgeschützt,
		// sobald ein geschützter Wert an sie übergeben wird.
		for _, arg := range args {
			if variable, ok := arg.(*ast.VarNode); ok {
				a.protect(variable.Name)
			}
		}
	}
	return anyTainted
}

func (a *secureAnalyzer) addViolation(line int, function string) {
	a.violations = append(a.violations, secureViolation{line: line, function: function})
}

// secureBaseName liefert den Namen vor einem Objektzugriff. Ein geschützter
// Container schützt konservativ auch seine Felder.
func secureBaseName(name string) string {
	if index := strings.IndexByte(name, '.'); index >= 0 {
		return name[:index]
	}
	return name
}

func secureExprName(expr ast.Expr) (string, bool) {
	if variable, ok := expr.(*ast.VarNode); ok {
		return variable.Name, true
	}
	return "", false
}

// secureAllowedFunction enthält nachweislich unkritische Umwandlungen. Die
// Liste bleibt bewusst klein.
func secureAllowedFunction(name string) bool {
	switch name {
	case "len", "isempty",
		"password.hash", "password.verify", "password.needsrehash":
		return true
	}
	return false
}

// secureOutputSink enthält die Ausgabekanäle, die vertrauliche Werte an den
// Browser, an Cookies/Header oder in Protokolle übergeben.
func secureOutputSink(name string) bool {
	switch name {
	case "web.write", "web.html", "web.render", "web.renderfile",
		"web.textbox", "web.textarea", "web.input", "web.hidden",
		"web.checkbox", "web.radiobutton", "web.listbox", "web.combobox",
		"web.button", "web.label",
		"web.redirect", "web.setheader", "web.setcookie", "web.setcontenttype",
		"debug.assert", "debug.assertequals":
		return true
	}
	return false
}

// transformSecureStatements fügt für Zuweisungen an geschützte Variablen eine
// Laufzeitmarkierung ein. Der Schutzstatus selbst bleibt unverändert.
func transformSecureStatements(stmts []ast.Stmt, protected map[string]bool) {
	for index, stmt := range stmts {
		stmts[index] = transformSecureStatement(stmt, protected)
	}
}

func transformSecureStatement(stmt ast.Stmt, protected map[string]bool) ast.Stmt {
	switch n := stmt.(type) {
	case *ast.AssignNode:
		if n.Value != nil && secureIsProtected(protected, n.Name) {
			n.Value = secureMarkExpr(n.Value)
		}
	case *ast.ArrayAssignNode:
		if n.Value != nil && secureIsProtected(protected, n.Name) {
			n.Value = secureMarkExpr(n.Value)
		}
	case *ast.CompoundAssignNode:
		// Zusammengesetzte Zuweisungen werden in eine normale Zuweisung
		// umgeschrieben, damit auch das Ergebnis markiert wird.
		if variable, ok := n.Left.(*ast.VarNode); ok && secureIsProtected(protected, variable.Name) {
			if op, ok := secureBinaryOp(n.Op); ok {
				return &ast.AssignNode{
					Loc:   n.Loc,
					Name:  variable.Name,
					Value: secureMarkExpr(&ast.BinOpNode{Loc: n.Loc, Op: op, Left: n.Left, Right: n.Right}),
				}
			}
		}
	case *ast.PublicNode:
		if n.Value != nil && secureIsProtected(protected, n.Name) {
			n.Value = secureMarkExpr(n.Value)
		}
	case *ast.IfNode:
		for index := range n.Branches {
			transformSecureStatements(n.Branches[index].Body, protected)
		}
		transformSecureStatements(n.Else, protected)
	case *ast.SelectNode:
		for index := range n.Cases {
			transformSecureStatements(n.Cases[index].Body, protected)
		}
		transformSecureStatements(n.Default, protected)
	case *ast.ForNode:
		transformSecureStatements(n.Body, protected)
	case *ast.ForEachNode:
		if secureExprProtected(n.Iterable, protected) {
			n.Iterable = secureMarkExpr(n.Iterable)
		}
		transformSecureStatements(n.Body, protected)
	case *ast.WhileNode:
		transformSecureStatements(n.Body, protected)
	case *ast.DoLoopNode:
		transformSecureStatements(n.Body, protected)
	case *ast.SubNode:
		transformSecureStatements(n.Body, protected)
	case *ast.FuncNode:
		transformSecureStatements(n.Body, protected)
	case *ast.TryNode:
		transformSecureStatements(n.TryBody, protected)
		if n.HasCatch {
			transformSecureStatements(n.CatchBody, protected)
		}
		if n.HasFinally {
			transformSecureStatements(n.FinallyBody, protected)
		}
	case *ast.MultiStmtNode:
		for index, inner := range n.Stmts {
			n.Stmts[index] = transformSecureStatement(inner, protected)
		}
	}
	return stmt
}

func secureIsProtected(protected map[string]bool, name string) bool {
	return protected[secureBaseName(name)]
}

// secureExprProtected prüft, ob ein Ausdruck erkennbar aus einer geschützten
// Variablen stammt. Die Prüfung dient nur der Laufzeitmarkierung; die
// vollständige Analyse bleibt im secureAnalyzer.
func secureExprProtected(expr ast.Expr, protected map[string]bool) bool {
	switch n := expr.(type) {
	case *ast.VarNode:
		return secureIsProtected(protected, n.Name)
	case *ast.MapIndexNode:
		return secureExprProtected(n.Base, protected)
	case *ast.CallExprNode:
		return secureIsProtected(protected, n.Name)
	case *ast.ArrayLiteralNode:
		for _, element := range n.Elements {
			if secureExprProtected(element, protected) {
				return true
			}
		}
	}
	return false
}

// secureBinaryOp übersetzt eine zusammengesetzte Zuweisung in die
// entsprechende Grundrechenart.
func secureBinaryOp(op token.Type) (token.Type, bool) {
	switch op {
	case token.PLUS_ASSIGN:
		return token.PLUS, true
	case token.MINUS_ASSIGN:
		return token.MINUS, true
	case token.MUL_ASSIGN:
		return token.MUL, true
	case token.DIV_ASSIGN:
		return token.DIV, true
	}
	return op, false
}

func secureMarkExpr(expr ast.Expr) ast.Expr {
	return &ast.CallExprNode{
		Loc:  expr.Pos(),
		Name: secureMarkFunction,
		Args: []ast.Expr{expr},
	}
}

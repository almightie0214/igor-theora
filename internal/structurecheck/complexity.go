package structurecheck

import (
	"go/ast"
	"go/token"
)

func functionComplexity(body *ast.BlockStmt) (int, int) {
	if body == nil {
		return 1, 0
	}
	complexity := 1
	ast.Walk(complexityVisitor{complexity: &complexity, root: body}, body)
	nesting := nestingDepth(body.List, 0)
	return complexity, nesting
}

type complexityVisitor struct {
	complexity *int
	root       ast.Node
}

func (visitor complexityVisitor) Visit(node ast.Node) ast.Visitor {
	if node == nil {
		return nil
	}
	if node != visitor.root {
		if _, nested := node.(*ast.FuncLit); nested {
			return nil
		}
	}
	switch current := node.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
		(*visitor.complexity)++
	case *ast.CaseClause:
		if current.List != nil {
			(*visitor.complexity)++
		}
	case *ast.CommClause:
		if current.Comm != nil {
			(*visitor.complexity)++
		}
	case *ast.BinaryExpr:
		if current.Op == token.LAND || current.Op == token.LOR {
			(*visitor.complexity)++
		}
	}
	return visitor
}

func nestingDepth(statements []ast.Stmt, depth int) int {
	maximum := depth
	for _, statement := range statements {
		maximum = max(maximum, statementNesting(statement, depth))
	}
	return maximum
}

func statementNesting(statement ast.Stmt, depth int) int {
	switch current := statement.(type) {
	case *ast.IfStmt:
		return ifNesting(current, depth)
	case *ast.ForStmt:
		return max(
			depth+1,
			expressionNesting(current.Init, depth),
			expressionNesting(current.Cond, depth),
			expressionNesting(current.Post, depth),
			nestingDepth(current.Body.List, depth+1),
		)
	case *ast.RangeStmt:
		return max(
			depth+1,
			expressionNesting(current.Key, depth),
			expressionNesting(current.Value, depth),
			expressionNesting(current.X, depth),
			nestingDepth(current.Body.List, depth+1),
		)
	case *ast.SwitchStmt:
		return max(expressionNesting(current.Init, depth), expressionNesting(current.Tag, depth), clauseNesting(current.Body.List, depth))
	case *ast.TypeSwitchStmt:
		return max(expressionNesting(current.Init, depth), expressionNesting(current.Assign, depth), clauseNesting(current.Body.List, depth))
	case *ast.SelectStmt:
		return clauseNesting(current.Body.List, depth)
	case *ast.BlockStmt:
		return nestingDepth(current.List, depth)
	case *ast.LabeledStmt:
		return statementNesting(current.Stmt, depth)
	default:
		return expressionNesting(statement, depth)
	}
}

func ifNesting(statement *ast.IfStmt, depth int) int {
	branchDepth := depth + 1
	maximum := max(
		branchDepth,
		expressionNesting(statement.Init, depth),
		expressionNesting(statement.Cond, depth),
		nestingDepth(statement.Body.List, branchDepth),
	)
	if statement.Else == nil {
		return maximum
	}
	if alternative, sameLevel := statement.Else.(*ast.IfStmt); sameLevel {
		return max(maximum, ifNesting(alternative, depth))
	}
	return max(maximum, statementNesting(statement.Else.(ast.Stmt), branchDepth))
}

func clauseNesting(clauses []ast.Stmt, depth int) int {
	maximum := depth
	for _, item := range clauses {
		clauseDepth := depth + 1
		switch clause := item.(type) {
		case *ast.CaseClause:
			maximum = max(maximum, clauseDepth, expressionNesting(clause, depth), nestingDepth(clause.Body, clauseDepth))
		case *ast.CommClause:
			maximum = max(maximum, clauseDepth, expressionNesting(clause.Comm, depth), nestingDepth(clause.Body, clauseDepth))
		}
	}
	return maximum
}

func expressionNesting(node ast.Node, depth int) int {
	if node == nil {
		return depth
	}
	visitor := &literalNestingVisitor{depth: depth, maximum: depth}
	ast.Walk(visitor, node)
	return visitor.maximum
}

type literalNestingVisitor struct {
	depth   int
	maximum int
}

func (visitor *literalNestingVisitor) Visit(node ast.Node) ast.Visitor {
	if _, ok := node.(*ast.FuncLit); !ok {
		return visitor
	}
	visitor.maximum = max(visitor.maximum, visitor.depth+1)
	return nil
}

package studio

func wallBudget(value uint64) BudgetSnapshot {
	return BudgetSnapshot{Source: "test", WallMilliseconds: &BudgetLimit{Value: value, Source: "test", Principal: "operator", Reason: "bounded fixture"}}
}

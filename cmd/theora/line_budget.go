package main

import (
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/policy"
)

func engineLineBudget(b policy.Budget) engine.LineBudget {
	return engine.LineBudget{CoreLines: b.CoreLines, CorePackageLines: b.CorePackageLines, CmdTheoraLines: b.CmdTheoraLines, CorePackages: b.CorePackages, SQLiteTables: b.SQLiteTables}
}

func measureLines(root string) (engine.LineBudget, error) {
	count, err := policy.MeasureBudget(root)
	value := engineLineBudget(count.Budget)
	value.PackageLines = count.PackageLines
	return value, err
}

func readLineBudget(data []byte) (engine.LineBudget, error) {
	budget, err := policy.ParseBudget(data)
	return engineLineBudget(budget), err
}

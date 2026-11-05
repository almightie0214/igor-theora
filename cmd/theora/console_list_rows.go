package main

import "maps"

func consoleListRow(row consoleRow) consoleRow {
	list := maps.Clone(row)
	delete(list, "spec")
	delete(list, "touches")
	return list
}

func consoleListRows(rows []consoleRow) []consoleRow {
	if rows == nil {
		return nil
	}
	list := make([]consoleRow, 0, len(rows))
	for _, row := range rows {
		list = append(list, consoleListRow(row))
	}
	return list
}

func consoleSnapshotList(data consoleData) consoleData {
	data.Tasks = consoleListRows(data.Tasks)
	data.GraphTasks = consoleListRows(data.GraphTasks)
	return data
}

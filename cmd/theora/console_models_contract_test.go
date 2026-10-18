package main

import (
	"github.com/almightie0214/igor-theora/core/config"
)

type consoleRolesSnapshot struct {
	Roles     map[string][]config.Role `json:"roles"`
	Inherited map[string]string        `json:"roles_inherited"`
	Revision  string                   `json:"revision"`
}

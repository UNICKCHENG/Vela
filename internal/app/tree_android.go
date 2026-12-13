package app

import (
	"github.com/egoist/mygo"

	"vela/internal/syncer"
)

func init() { syncer.CallTree = mygo.Native("velatree").Call }

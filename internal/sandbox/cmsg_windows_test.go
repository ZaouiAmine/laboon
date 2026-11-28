package sandbox

func cmsgControl(ctl []byte) { (&dguest{ft: newFtable()}).sendRights(ctl) }

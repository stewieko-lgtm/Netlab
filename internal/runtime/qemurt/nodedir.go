package qemurt

// NodeDir düğümün çalışma dizinini döner (rt.NodeDirProvider); Remove ile silinir.
func (r *Runtime) NodeDir(labID, nodeID string) string {
	return r.dirFor(labID, nodeID)
}

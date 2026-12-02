package bootstrap

import (
	"fmt"

	"github.com/OpenNSW/core/artifact"
	nswaudit "github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/catalog"
	nswstorage "github.com/OpenNSW/core/platform/storage"
	"github.com/OpenNSW/nsw-srilanka/internal/tasks"
)

// newFileHandler builds the storage HTTP handler wired with the deployment's
// uploaders and audit client.
func newFileHandler(stack *nswstorage.Stack, refs nswstorage.FileRefs, auditor nswaudit.Auditor) *nswstorage.FileHandler {
	return nswstorage.NewFileHandler(stack.Service, refs,
		nswstorage.WithUploads(stack.Uploads),
		nswstorage.WithMachineUploads(stack.MachineUploads),
		nswstorage.WithAuditor(auditor),
	)
}

// taskFileBinding builds the task handler's FileBinding. In proxy mode a
// stored file value is the owning service's file reference, and the FileDiff
// holds its lowercase hex SHA-256. That is the target_id core's storage audit
// records carry (recordedKey), so the task and storage records join.
func taskFileBinding(cfg nswstorage.Config, refs tasks.FileRefs, artifacts *artifact.Set) *tasks.FileBinding {
	var opts []tasks.FileBindingOption
	if cfg.IsProxy() {
		opts = append(opts, tasks.WithHashedAuditValues())
	}
	return tasks.NewFileBinding(refs, stepNamespace(artifacts), tasks.RenderConfigs(artifacts), opts...)
}

// internalUploadTypesByClient turns storage.allowedInternalUploadTypes, keyed by
// a client's name in the global catalog, into the types by client ID. A name the
// catalog does not list is an error: the types would be granted to no one. A
// proxy deployment serves no internal upload route, so it reads none.
func internalUploadTypesByClient(cfg nswstorage.Config, cat *catalog.Catalog) (map[string][]string, error) {
	if cfg.IsProxy() {
		return nil, nil
	}
	byClientID := make(map[string][]string, len(cfg.AllowedInternalUploadTypes))
	for name, types := range cfg.AllowedInternalUploadTypes {
		clientID, ok := cat.Clients[name]
		if !ok {
			return nil, fmt.Errorf("storage.allowedInternalUploadTypes: %q is not a client in the catalog", name)
		}
		byClientID[clientID] = types
	}
	return byClientID, nil
}

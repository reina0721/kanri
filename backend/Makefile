.DEFAULT_GOAL := release
TARGETS := prepare check run test vet verify race arch-static test-l1 gate-auto coord-check surface-check release release-amd64 release-arm64 release-host release-audit doccheck dev-db-up dev-db-down
.PHONY: $(TARGETS)
export GO

$(TARGETS):
	@./tools/go --task $@

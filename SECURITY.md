# Security Policy

Please do not disclose unpatched vulnerabilities, sensitive disk layouts, or `dm-crypt` parameters in public issues.

Please report security issues privately via GitHub Security Advisories (`https://github.com/Meli0dass/fsfootprint/security/advisories/new`). Reports should include affected versions, reproduction steps, and impact assessment.

`fsfootprint` operates read-only by default, yet still reads block device metadata; run tests in isolated environments and verify targets are not production write workloads.

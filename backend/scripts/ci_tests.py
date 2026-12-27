"""Run from backend/. Compare fresh Go JSON results with Go's own test inventory."""

import argparse
from collections import Counter, defaultdict
import json
import os
import re
import subprocess
import sys


ROOT = "github.com/Wei-Shaw/sub2api/internal/"
SERVICE, HANDLER, REPO = (ROOT + pkg for pkg in ("service", "handler", "repository"))
ADMIN = HANDLER + "/admin"
TLS, ROUTES, MIDDLEWARE = (ROOT + pkg for pkg in ("pkg/tlsfingerprint", "server/routes", "middleware"))
ALL = r"^(Test|Fuzz|Example)"
AUDIT = ROOT + "securityaudit"
AUDIT_TESTS = {
    "TestPromptAuditMigrationSchemaAndLeakageGate",
    "TestPromptAuditDatabasePersistsFullPromptOnEventsOnly",
    "TestPromptAuditRepositoryAdmissionClaimFencingAndEventTransaction",
    "TestPromptAuditRepositoryForeignKeysFiltersAndStableIdentitySnapshots",
    "TestPromptAuditRepositoryHighWaterAndSafeDeletion",
    "TestPromptAuditServiceConfirmationKeepsPostPreviewEventsAndConcurrentDeletesAreSafe",
    "TestRedisPayloadStoreRoundTripTTLNamespaceAndDelete",
    "TestPromptRuntimeAggregatesConfigWorkersQueueRedisEndpointsAndGuardMetrics",
    "TestPromptAuditConfigCASSecretRoundTripInvalidationAndTTL",
}
# All tests deferred for SCOPED_ADMIN_TEST_DSN must also be selected here.
POSTGRES = r"^Test(Postgres|Scoped|LegacyAdminKey|AdminFullAccess|AccountProxySelection|ProxySample)"
DUAL = {
    "TestPostgresBaselineV0228Migrations",
    "TestPostgresBaselineV0232MigrationPreservesExisting8KPrice",
    "TestPostgresReferenceImagePricingAndSettlement",
    "TestPostgresVideoTaskSettlement",
    "TestPostgresCompatibleVideoTaskSettlement",
    "TestPostgresMediaTaskSettlement",
}
GATEWAY = {
    MIDDLEWARE: {"TestRateLimiterSetsTTLAndDoesNotRefresh", "TestRateLimiterFixesMissingTTL"},
    ROUTES: {"TestAuthRegisterRateLimitThresholdHitReturns429", "TestMCPOAuthOfficialGoSDKInteroperability"},
    TLS: {"TestBuildClientHelloSpecNewFields"},
}
EXTERNAL_TLS = {"TestDialerAgainstCaptureServer", "TestJA3Fingerprint", "TestAllProfiles"}
OPTIONAL = {
    SERVICE: {"TestContentModerationTypeSafeLive", "TestEstimateOpenAIInputTokens_CompareWithOpenAIAPI",
              "TestPluginRuntimeIntegration"},
    TLS: {"TestDialerBasicConnection", "TestJA3Fingerprint", "TestAllProfiles"},
    ROOT + "pkg/openaivideo": {"TestFFmpegFixturesValidate"},
}


def unit_shards(packages):
    # Preserve shared process state and execution order within each package.
    if not {SERVICE, HANDLER} <= set(packages):
        raise SystemExit("Missing service or handler package")
    return {
        "service": [SERVICE],
        "handler": [HANDLER],
        "other": [pkg for pkg in packages if pkg not in (SERVICE, HANDLER)],
    }


def verify(expected, passed, skipped, unit=False):
    if not expected:
        raise SystemExit("Empty test inventory")
    for pkg, name in skipped:
        parent = name.split("/")[0]
        deferred = ((pkg in (REPO, ADMIN, SERVICE) and re.match(POSTGRES, parent))
                    or (pkg == AUDIT and parent in AUDIT_TESTS))
        if not unit or not (deferred or parent in OPTIONAL.get(pkg, set())):
            raise SystemExit(f"Unexpected skip: {pkg} {name}")
        print(f"Unit skip ({'PostgreSQL' if deferred else 'optional fixture'}): {pkg} {name}")
    actual = Counter(case for case in passed + skipped if "/" not in case[1])
    if actual != Counter(expected):
        missing = sorted(expected - actual.keys())
        extra = sorted(case for case, count in actual.items() if case not in expected or count != 1)
        raise SystemExit(f"Test inventory mismatch: missing={missing[:10]}, extra or duplicate={extra[:10]}")
    print(f"Verified {len(expected)} top-level tests; including children: "
          f"{len(passed)} passed, {len(skipped)} skipped")


def go_test(tags, packages, *flags):
    args = ["go", "test", "-count=1", "-json", "-tags=" + tags, *flags, *packages]
    # Keep diagnostics from failing tests and package setup without dumping successful cases.
    logs = defaultdict(lambda: defaultdict(list))
    finished = set()
    with subprocess.Popen(args, stdout=subprocess.PIPE) as process:
        for line in process.stdout:
            event = json.loads(line)
            pkg, action = event.get("Package"), event["Action"]
            if action == "build-output":
                print(event["Output"], end="", file=sys.stderr)
            elif action == "output":
                logs[pkg][event.get("Test")].append(event["Output"])
            elif event.get("Test") and action == "pass":
                logs[pkg].pop(event["Test"], None)
            elif not event.get("Test") and action in ("pass", "skip", "fail"):
                if action == "fail":
                    for lines in logs[pkg].values():
                        print("".join(lines), file=sys.stderr)
                logs.pop(pkg, None)
                finished.add(pkg)
            yield event
    if process.returncode or finished != set(packages):
        for package in logs.values():
            for lines in package.values():
                print("".join(lines), file=sys.stderr)
        raise SystemExit(f"go test exited {process.returncode}; unfinished: {set(packages) - finished}")


def inventory(tags, packages):
    cases = set()
    for event in go_test(tags, packages, "-list=" + ALL):
        name = event.get("Output", "").strip()
        if re.fullmatch(r"(Test|Fuzz|Example)\w*", name):
            cases.add((event["Package"], name))
    return cases


def test_files(tags, scope="./..."):
    template = ("{{range .TestGoFiles}}{{println $.ImportPath .}}{{end}}"
                "{{range .XTestGoFiles}}{{println $.ImportPath .}}{{end}}")
    output = subprocess.check_output(["go", "list", "-tags=" + tags, "-f", template, scope], text=True)
    return {tuple(line.split(" ", 1)) for line in output.splitlines() if line}


def special_packages(tagged, baseline, allowed):
    packages = {pkg for pkg, _ in tagged - baseline}
    unknown = packages - set(allowed)
    if unknown:
        raise SystemExit(f"Classify new tagged test packages in CI: {sorted(unknown)}")
    return packages


def special_cases(suite, tagged, unit):
    added = tagged - unit
    if suite == "postgres":
        return added | {(pkg, name) for pkg, name in tagged if re.match(POSTGRES, name)}
    required = {(pkg, name) for pkg, names in GATEWAY.items() for name in names}
    if not required <= tagged:
        raise SystemExit(f"Missing gateway tests: {required - tagged}")
    return (added | required) - {(TLS, name) for name in EXTERNAL_TLS}


def tagged_inventory(suite, tags, packages, cases):
    if suite == "gateway":
        # Compare files against an untagged build to exclude ordinary !unit stubs.
        # Repository integration files already run in their own fixture.
        baseline = test_files("") | test_files("integration", REPO)
    else:
        baseline = test_files("unit")
    changed = special_packages(test_files(tags), baseline, packages)
    # Only packages with added files need a second test binary for the comparison.
    unit = {(pkg, name) for pkg, name in cases if pkg not in changed}
    if changed:
        unit |= inventory("unit", sorted(changed))
    expected = special_cases(suite, cases, unit)
    names = sorted({name for _, name in expected})
    # A shared -run expression must never enable a namesake external TLS diagnostic.
    if suite == "gateway" and EXTERNAL_TLS.intersection(names):
        raise SystemExit("Gateway test name conflicts with an external TLS diagnostic")
    return expected, "^(" + "|".join(names) + ")$"


def run(suite, discover=False):
    unit = suite in ("service", "handler", "other")
    tags, pattern, flags = "unit", ALL, []
    if unit:
        packages = subprocess.check_output(["go", "list", "-tags=unit", "./..."], text=True).splitlines()
        packages = unit_shards(packages)[suite]
    elif suite == "audit":
        if not discover and not all(os.getenv(key) for key in ("PROMPT_AUDIT_TEST_POSTGRES_DSN", "PROMPT_AUDIT_TEST_REDIS_ADDR")):
            raise SystemExit("Set isolated prompt audit PostgreSQL and Redis fixtures")
        packages = [AUDIT]
        pattern = "^(" + "|".join(sorted(AUDIT_TESTS)) + ")$"
    elif suite == "postgres":
        if not discover and not all(os.getenv(key) for key in ("CHANNEL_DETECTION_TEST_DSN", "SCOPED_ADMIN_TEST_DSN")):
            raise SystemExit("Set CHANNEL_DETECTION_TEST_DSN and SCOPED_ADMIN_TEST_DSN to isolated PostgreSQL fixtures")
        tags, packages = "unit,postgres", [REPO, SERVICE, ADMIN]
    elif suite == "repository":
        tags, packages = "integration", [REPO]
        # Dual-tag migration and settlement tests run in postgres, where the DSN is present.
        flags = ["-skip=^(" + "|".join(sorted(DUAL)) + ")$"]
    elif suite == "gateway":
        tags, packages = "integration,mcp_go_client_oauth", list(GATEWAY)
    else:
        raise SystemExit(f"Unknown suite {suite}")

    cases = inventory(tags, packages)
    if suite == "audit":
        expected = {(AUDIT, name) for name in AUDIT_TESTS}
    elif suite in ("postgres", "gateway"):
        expected, pattern = tagged_inventory(suite, tags, packages, cases)
    else:
        expected = {(pkg, name) for pkg, name in cases if re.match(pattern, name)}
    if suite in ("postgres", "repository"):
        dual = {(REPO, name) for name in DUAL}
        if not dual <= expected:
            raise SystemExit(f"Missing dual-tag tests: {dual - expected}")
        if suite == "repository":
            expected -= dual
            required = {(REPO, "TestAPIKeyRepoSuite"), (REPO, "TestAuthCacheBatchRedis")}
        else:
            required = {
                (REPO, "TestScopedAdminKeyPostgresMigrationAndLifecycle"),
                (SERVICE, "TestScopedAdminPostgresRollbackAndCommitFailureDoNotPublish"),
                (ADMIN, "TestLegacyAdminKeyRotationPostgres"),
            }
        if not required <= expected:
            raise SystemExit(f"Missing {suite} fixture tests: {required - expected}")
    if not expected or not expected <= cases:
        raise SystemExit(f"Empty suite or missing tests: {expected - cases}")
    print(f"{suite}: {len(packages)} packages, {len(expected)} top-level tests", flush=True)
    if discover:
        return
    passed, skipped = [], []
    for event in go_test(tags, packages, "-run=" + pattern, *flags):
        if event.get("Test") and event["Action"] in ("pass", "skip"):
            results = passed if event["Action"] == "pass" else skipped
            results.append((event["Package"], event["Test"]))
    verify(expected, passed, skipped, unit)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("suite")
    parser.add_argument("--discover", action="store_true", help="List and validate only, without running tests")
    args = parser.parse_args()
    run(args.suite, args.discover)

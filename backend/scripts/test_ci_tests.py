import unittest

import ci_tests as ci


class TestCI(unittest.TestCase):
    def test_unclassified_special_package_fails(self):
        known = {(ci.ROUTES, "mcp_test.go")}
        baseline = {("other", "ordinary_test.go")}
        files = known | baseline | {("new/module", "extra_external_test.go")}
        with self.assertRaisesRegex(SystemExit, "new/module"):
            ci.special_packages(files, baseline, {ci.ROUTES})
        self.assertEqual(ci.special_packages(known | baseline, baseline, {ci.ROUTES}), {ci.ROUTES})

    def test_new_gateway_cases_run_without_external_tls(self):
        required = {(pkg, name) for pkg, names in ci.GATEWAY.items() for name in names}
        local = {(ci.ROUTES, "TestNewSDK"), (ci.MIDDLEWARE, "FuzzLocal"), (ci.TLS, "ExampleLocal")}
        baseline = {(ci.ROUTES, "TestOrdinary")}
        external = {(ci.TLS, name) for name in ("TestAllProfiles", "TestJA3Fingerprint",
                                               "TestDialerAgainstCaptureServer")}
        expected = ci.special_cases("gateway", required | baseline | local | external, baseline)
        self.assertEqual(expected, required | local)
        with self.assertRaises(SystemExit):
            ci.special_cases("gateway", local, baseline)

    def test_new_postgres_cases_need_no_naming_convention(self):
        baseline = {(ci.REPO, "TestOrdinary"), (ci.ADMIN, "TestLegacyAdminKeyRotationPostgres")}
        tagged = {(ci.REPO, "TestFreshMigration"), (ci.SERVICE, "TestAccountTransactions")}
        expected = ci.special_cases("postgres", baseline | tagged, baseline)
        self.assertEqual(expected, tagged | {(ci.ADMIN, "TestLegacyAdminKeyRotationPostgres")})

    def test_unit_shards_cover_new_and_nested_packages_once(self):
        packages = [ci.SERVICE, ci.HANDLER, ci.ADMIN, ci.REPO, ci.SERVICE + "/new"]
        shards = ci.unit_shards(packages)
        self.assertEqual(shards["service"], [ci.SERVICE])
        self.assertEqual(shards["handler"], [ci.HANDLER])
        self.assertCountEqual([pkg for group in shards.values() for pkg in group], packages)
        with self.assertRaises(SystemExit):
            ci.unit_shards([ci.HANDLER])

    def test_fuzz_seeds_and_examples_are_checked(self):
        fuzz = ("module/pkg", "FuzzHeaders")
        example = ("module/pkg", "ExampleOAuth")
        ci.verify({fuzz, example}, [fuzz, ("module/pkg", "FuzzHeaders/seed#0"), example], [])
        with self.assertRaises(SystemExit):
            ci.verify({fuzz, example}, [example], [])

    def test_security_audit_is_mandatory_with_fixtures(self):
        case = (ci.AUDIT, "TestPromptAuditMigrationSchemaAndLeakageGate")
        ci.verify({case}, [], [case], unit=True)
        with self.assertRaises(SystemExit):
            ci.verify({case}, [], [case])

    def test_result_requires_every_case_exactly_once(self):
        case = ("module/pkg", "TestOne")
        other = ("module/pkg", "TestTwo")
        ci.verify({case}, [case], [])
        for actual in [[], [case, case], [other], [case, other]]:
            with self.subTest(actual=actual), self.assertRaises(SystemExit):
                ci.verify({case}, actual, [])

    def test_skipped_children_fail_even_if_parent_passed(self):
        case = ("module/pkg", "TestOne")
        with self.assertRaises(SystemExit):
            ci.verify({case}, [case], [("module/pkg", "TestOne/child")])

    def test_missing_and_empty_suites_fail(self):
        with self.assertRaises(SystemExit):
            ci.verify(set(), [], [])

    def test_only_unit_can_defer_dsn_tests(self):
        case = (ci.REPO, "TestAccountProxySelectionLargePoolAndTransactionalLeastUsed")
        ci.verify({case}, [], [case], unit=True)
        with self.assertRaises(SystemExit):
            ci.verify({case}, [], [case])
        unexpected = (ci.REPO, "TestOther")
        with self.assertRaises(SystemExit):
            ci.verify({unexpected}, [], [unexpected], unit=True)


if __name__ == "__main__":
    unittest.main()

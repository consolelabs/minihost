# minihost Test Matrix

Written by `sim/trace.py`. Never edit it by hand: change the model or a test, then run the script.

- proved: a Go or Swift test asserts this move and says so in a `// covers:` line.
- model only: a simulator case goes through it, no code test covers it.
- gap: nothing tests it.

A test name proves nothing. A test called after a case can stop earlier than the case, or end in another state, so only its `// covers:` line counts.

<!-- table: matrix-summary | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| Machine | Transitions | Proved | Model only | Gap | Simulated |
|---|---|---|---|---|---|
| `sm-host` | 49 | 10 | 13 | 26 | yes |
| `sm-job` | 60 | 9 | 7 | 44 | yes |
| `sm-apply` | 34 | 31 | 2 | 1 | yes |
| `sm-device` | 19 | 18 | 1 | 0 | yes |
| `sm-run-state` | 15 | 14 | 0 | 1 | no |
| `sm-lock` | 4 | 4 | 0 | 0 | yes |
| `sm-restore-phase` | 14 | 14 | 0 | 0 | no |
| `sm-refresh` | 8 | 8 | 0 | 0 | no |
| `sm-sheet` | 15 | 15 | 0 | 0 | no |
| `sm-handoff` | 114 | 114 | 0 | 0 | yes |
| `sm-node` | 48 | 39 | 9 | 0 | yes |
| `sm-setup` | 57 | 0 | 57 | 0 | yes |
| `sm-add` | 32 | 0 | 32 | 0 | yes |
| `sm-thing` | 29 | 0 | 29 | 0 | yes |
| All | 498 | 276 | 150 | 72 | |

## Host lifecycle (`sm-host`)

<!-- table: matrix-sm-host | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `H1` | `fresh` | `bootstrap_ok` | `bootstrapped` | TC-HOST-01 | none | none | model only |
| `H1r` | `fresh` | `bootstrap_ok` | `fresh` | no case | none | none | gap |
| `H2` | `fresh` | `bootstrap_fail` | `fresh` | no case | none | none | gap |
| `H3` | `fresh` | `restore_start` | `restoring` | TC-HOST-08, TC-HOST-11, TC-HOST-12, TC-VERB-06, TC-VERB-09 | none | none | model only |
| `H3r` | `fresh` | `restore_start` | `fresh` | TC-VERB-06, TC-VERB-09 | none | none | model only |
| `H4` | `bootstrapped` | `plan_clean` | `converged` | TC-HOST-01 | none | none | model only |
| `H5` | `bootstrapped` | `drift_detected` | `drifted` | no case | none | none | gap |
| `H6` | `bootstrapped` | `apply_ok` | `converged` | no case | none | none | gap |
| `H6r` | `bootstrapped` | `apply_ok` | `bootstrapped` | no case | none | none | gap |
| `H7` | `bootstrapped` | `apply_partial_fail` | `degraded` | no case | none | none | gap |
| `H8` | `bootstrapped` | `health_fail` | `degraded` | no case | none | none | gap |
| `H9` | `bootstrapped` | `restore_start` | `restoring` | no case | none | none | gap |
| `H9r` | `bootstrapped` | `restore_start` | `bootstrapped` | no case | none | none | gap |
| `H10` | `converged` | `plan_clean` | `converged` | no case | none | none | gap |
| `H11` | `converged` | `drift_detected` | `drifted` | TC-HOST-02 | none | none | model only |
| `H12` | `converged` | `health_fail` | `degraded` | TC-HOST-03 | none | none | model only |
| `H13` | `converged` | `upgrade_start` | `upgrading` | TC-HOST-05, TC-HOST-07 | `TestUpgrade_TC_HOST_05_HappyPathWithSnapshot` | none | proved |
| `H13r` | `converged` | `upgrade_start` | `converged` | TC-HOST-06, TC-VERB-05 | `TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot` | none | proved |
| `H14` | `converged` | `restore_start` | `restoring` | no case | none | none | gap |
| `H14r` | `converged` | `restore_start` | `converged` | no case | none | none | gap |
| `H15` | `drifted` | `apply_ok` | `converged` | TC-HOST-02 | none | none | model only |
| `H15r` | `drifted` | `apply_ok` | `drifted` | TC-HOST-04 | none | none | model only |
| `H16` | `drifted` | `apply_partial_fail` | `degraded` | no case | none | none | gap |
| `H17` | `drifted` | `plan_clean` | `converged` | no case | none | none | gap |
| `H18` | `drifted` | `drift_detected` | `drifted` | no case | none | none | gap |
| `H19` | `drifted` | `health_fail` | `degraded` | TC-HOST-04 | none | none | model only |
| `H20` | `drifted` | `restore_start` | `restoring` | no case | none | none | gap |
| `H20r` | `drifted` | `restore_start` | `drifted` | no case | none | none | gap |
| `H21` | `degraded` | `apply_ok` | `converged` | no case | none | none | gap |
| `H21r` | `degraded` | `apply_ok` | `degraded` | TC-HOST-03 | none | none | model only |
| `H22` | `degraded` | `apply_partial_fail` | `degraded` | no case | none | none | gap |
| `H23` | `degraded` | `health_fail` | `degraded` | no case | none | none | gap |
| `H24` | `degraded` | `drift_detected` | `degraded` | no case | none | none | gap |
| `H25` | `degraded` | `rollback_ok` | `converged` | TC-HOST-07 | none | none | model only |
| `H26` | `degraded` | `restore_start` | `restoring` | TC-HOST-09 | none | none | model only |
| `H26r` | `degraded` | `restore_start` | `degraded` | no case | none | none | gap |
| `H27` | `upgrading` | `upgrade_ok` | `converged` | TC-HOST-05 | `TestUpgrade_TC_HOST_05_HappyPathWithSnapshot` | none | proved |
| `H28` | `upgrading` | `upgrade_fail` | `degraded` | TC-HOST-07 | `TestUpgrade_TC_APPLY_11_FirstStepFailRollsBack`, `TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot` | none | proved |
| `H29` | `upgrading` | `rollback_ok` | `converged` | no case | none | none | gap |
| `H30` | `upgrading` | `health_fail` | `degraded` | no case | none | none | gap |
| `H31` | `restoring` | `restore_ok` | `converged` | TC-HOST-08, TC-HOST-11, TC-VERB-06, TC-VERB-09 | `TestGateWalkResumesFromLastFinishedPhase`, `TestVMTargetSkipsHardwareGates` | none | proved |
| `H31r` | `restoring` | `restore_ok` | `restoring` | TC-HOST-12, TC-VERB-09 | `TestI9RefusesConvergeWithoutSecretsReady` | none | proved |
| `H32` | `restoring` | `restore_fail` | `degraded` | TC-HOST-09 | `TestActionFailureRecordsJournalAndReleasesLock`, `TestSecretsGateBlocksDaemons` | none | proved |
| `H33` | `restoring` | `rollback_ok` | `bootstrapped` | no case | none | none | gap |
| `H34` | `restoring` | `human_gate_hit` | `awaiting_human` | TC-HOST-11, TC-VERB-09 | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `H35` | `awaiting_human` | `human_gate_cleared` | `restoring` | TC-HOST-11, TC-VERB-09 | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `H36` | `awaiting_human` | `restore_fail` | `degraded` | no case | none | none | gap |
| `H37` | `awaiting_human` | `rollback_ok` | `bootstrapped` | TC-HOST-14 | none | none | model only |
| `H38` | `awaiting_human` | `human_gate_hit` | `awaiting_human` | TC-HOST-11 | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |

## Job lifecycle (`sm-job`)

<!-- table: matrix-sm-job | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `J1a` | `absent` | `stage_ok` | `absent` | TC-JOB-03 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` | none | proved |
| `J1b` | `absent` | `stage_ok` | `absent` | TC-JOB-04 | none | none | model only |
| `J1c` | `absent` | `stage_ok` | `absent` | TC-JOB-02 | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J1d` | `absent` | `stage_ok` | `absent` | TC-JOB-07 | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J1e` | `absent` | `stage_ok` | `staged` | TC-JOB-01 | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J2` | `absent` | `stage_refused` | `absent` | no case | none | none | gap |
| `J3a` | `staged` | `bootstrap_ok` | `staged` | no case | none | none | gap |
| `J3b` | `staged` | `bootstrap_ok` | `staged` | no case | none | none | gap |
| `J3c` | `staged` | `bootstrap_ok` | `staged` | no case | none | none | gap |
| `J3d` | `staged` | `bootstrap_ok` | `loaded` | TC-JOB-01 | none | none | model only |
| `J4` | `staged` | `bootstrap_fail` | `failing` | no case | none | none | gap |
| `J5` | `staged` | `retire` | `retired` | no case | none | none | gap |
| `J6` | `loaded` | `probe_ok` | `healthy` | TC-JOB-01, TC-JOB-05 | none | none | model only |
| `J7` | `loaded` | `probe_fail` | `rolling_back` | TC-JOB-08, TC-JOB-09 | none | none | model only |
| `J8` | `loaded` | `config_drift` | `drifted` | no case | none | none | gap |
| `J9a` | `loaded` | `retire` | `retired` | no case | none | none | gap |
| `J9b` | `loaded` | `retire` | `loaded` | no case | none | none | gap |
| `J10` | `healthy` | `probe_ok` | `healthy` | no case | none | none | gap |
| `J11` | `healthy` | `probe_fail` | `failing` | no case | none | none | gap |
| `J12` | `healthy` | `config_drift` | `drifted` | TC-JOB-05 | none | none | model only |
| `J13a` | `healthy` | `apply_update` | `healthy` | no case | none | none | gap |
| `J13b` | `healthy` | `apply_update` | `healthy` | TC-JOB-06 | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J13c` | `healthy` | `apply_update` | `healthy` | no case | none | none | gap |
| `J13d` | `healthy` | `apply_update` | `healthy` | no case | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J13e` | `healthy` | `apply_update` | `loaded` | no case | none | none | gap |
| `J13f` | `healthy` | `apply_update` | `healthy` | no case | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J14` | `healthy` | `update_refused` | `healthy` | no case | none | none | gap |
| `J15a` | `healthy` | `retire` | `retired` | TC-JOB-10 | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J15b` | `healthy` | `retire` | `healthy` | no case | none | none | gap |
| `J16a` | `drifted` | `apply_update` | `drifted` | no case | none | none | gap |
| `J16b` | `drifted` | `apply_update` | `drifted` | no case | none | none | gap |
| `J16c` | `drifted` | `apply_update` | `drifted` | no case | none | none | gap |
| `J16d` | `drifted` | `apply_update` | `drifted` | no case | none | none | gap |
| `J16e` | `drifted` | `apply_update` | `loaded` | TC-JOB-05 | `TestApply_JobGuards_TC_JOB_02_04_05_06_07_10` | none | proved |
| `J16f` | `drifted` | `apply_update` | `loaded` | no case | none | none | gap |
| `J17` | `drifted` | `update_refused` | `drifted` | no case | none | none | gap |
| `J18` | `drifted` | `config_drift` | `drifted` | no case | none | none | gap |
| `J19` | `drifted` | `probe_fail` | `failing` | no case | none | none | gap |
| `J20a` | `drifted` | `retire` | `retired` | no case | none | none | gap |
| `J20b` | `drifted` | `retire` | `drifted` | no case | none | none | gap |
| `J21a` | `failing` | `apply_update` | `failing` | no case | none | none | gap |
| `J21b` | `failing` | `apply_update` | `failing` | no case | none | none | gap |
| `J21c` | `failing` | `apply_update` | `failing` | no case | none | none | gap |
| `J21d` | `failing` | `apply_update` | `failing` | no case | none | none | gap |
| `J21e` | `failing` | `apply_update` | `loaded` | no case | none | none | gap |
| `J21f` | `failing` | `apply_update` | `loaded` | no case | none | none | gap |
| `J22` | `failing` | `update_refused` | `failing` | no case | none | none | gap |
| `J23` | `failing` | `probe_ok` | `healthy` | no case | none | none | gap |
| `J24` | `failing` | `probe_fail` | `failing` | no case | none | none | gap |
| `J25` | `failing` | `rollback_ok` | `healthy` | no case | none | none | gap |
| `J26a` | `failing` | `retire` | `retired` | no case | none | none | gap |
| `J26b` | `failing` | `retire` | `failing` | no case | none | none | gap |
| `J27` | `rolling_back` | `rollback_ok` | `healthy` | TC-JOB-08 | none | none | model only |
| `J28` | `rolling_back` | `rollback_fail` | `failing` | TC-JOB-09 | none | none | model only |
| `J29a` | `retired` | `stage_ok` | `retired` | no case | none | none | gap |
| `J29b` | `retired` | `stage_ok` | `retired` | no case | none | none | gap |
| `J29c` | `retired` | `stage_ok` | `retired` | no case | none | none | gap |
| `J29d` | `retired` | `stage_ok` | `retired` | no case | none | none | gap |
| `J29e` | `retired` | `stage_ok` | `staged` | no case | none | none | gap |
| `J30` | `retired` | `retire` | `retired` | no case | none | none | gap |

## Plan apply transaction (`sm-apply`)

<!-- table: matrix-sm-apply | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `A1a` | `idle` | `plan_created` | `idle` | TC-APPLY-10 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` | none | proved |
| `A1b` | `idle` | `plan_created` | `planned` | TC-APPLY-01, TC-APPLY-02, TC-APPLY-03, TC-APPLY-04, TC-APPLY-05, TC-APPLY-06, TC-APPLY-07, TC-APPLY-08, TC-APPLY-09, TC-APPLY-11, TC-APPLY-12, TC-APPLY-13, TC-APPLY-14, TC-APPLY-15, TC-APPLY-17, TC-APPLY-18 | `TestApply_TC_APPLY_01_HappyAndDryRun`, `TestJournalTransitions_SMApply` | none | proved |
| `A2a` | `planned` | `preflight_pass` | `planned` | TC-APPLY-12, TC-VERB-08, TC-VERB-29, TC-VERB-15 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14`, `TestRollback_KilledTx_Caddy_Sudoers_AckReset_TC_APPLY_13_VERB_08`, `TestUpgrade_TC_APPLY_12_ApplyLockHeldRefused`, `TestUpgrade_TC_APPLY_13_KilledTxAndPartialFailure`, `TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot` | none | proved |
| `A2b` | `planned` | `preflight_pass` | `planned` | TC-APPLY-05, TC-VERB-04 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` | none | proved |
| `A2c` | `planned` | `preflight_pass` | `planned` | TC-APPLY-14 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14` | none | proved |
| `A2d` | `planned` | `preflight_pass` | `planned` | TC-APPLY-02 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14`, `TestUpgrade_DegradedPreflightRefused` | none | proved |
| `A2e` | `planned` | `preflight_pass` | `planned` | TC-APPLY-03 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14`, `TestUpgrade_DegradedPreflightRefused` | none | proved |
| `A2f` | `planned` | `preflight_pass` | `planned` | TC-APPLY-04 | `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14`, `TestUpgrade_TC_APPLY_04_BrewLockRefused` | none | proved |
| `A2g` | `planned` | `preflight_pass` | `planned` | TC-APPLY-09, TC-VERB-05 | `TestUpgrade_TC_HOST_06_RefusedWithoutSnapshot` | none | proved |
| `A2i` | `planned` | `preflight_pass` | `planned` | TC-APPLY-17 | none | none | model only |
| `A2h` | `planned` | `preflight_pass` | `preflight_ok` | TC-APPLY-01, TC-APPLY-06, TC-APPLY-07, TC-APPLY-08, TC-APPLY-11, TC-APPLY-13, TC-APPLY-15, TC-APPLY-18 | `TestJournalTransitions_SMApply` | none | proved |
| `A3` | `planned` | `preflight_fail` | `planned` | no case | `TestApply_PreflightFailEstateRootDenied_A3` | none | proved |
| `A4` | `planned` | `reset` | `idle` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A4k` | `planned` | `process_killed` | `idle` | TC-APPLY-15 | none | none | model only |
| `A5` | `preflight_ok` | `step_ok` | `applying` | TC-APPLY-01, TC-APPLY-06, TC-APPLY-07, TC-APPLY-08, TC-APPLY-13, TC-APPLY-18 | `TestJournalTransitions_SMApply` | none | proved |
| `A6` | `preflight_ok` | `step_fail` | `rolling_back` | TC-APPLY-11, TC-VERB-04 | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11`, `TestJournalTransitions_SMApply` | none | proved |
| `A7` | `preflight_ok` | `reset` | `idle` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A8` | `preflight_ok` | `process_killed` | `partial_failed` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A9` | `applying` | `step_ok` | `applying` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A10` | `applying` | `all_steps_ok` | `verifying` | TC-APPLY-01, TC-APPLY-07 | `TestJournalTransitions_SMApply` | none | proved |
| `A11` | `applying` | `step_fail` | `rolling_back` | TC-APPLY-06, TC-APPLY-08, TC-VERB-04 | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11`, `TestJournalTransitions_SMApply` | none | proved |
| `A12` | `applying` | `process_killed` | `partial_failed` | TC-APPLY-13, TC-APPLY-18, TC-VERB-29 | `TestJournalTransitions_SMApply`, `TestKilledRestoreLeavesBrewAndSaysSo`, `TestUpgrade_TC_APPLY_13_KilledTxAndPartialFailure` | none | proved |
| `A13` | `verifying` | `verify_ok` | `committed` | TC-APPLY-01, TC-VERB-17 | `TestApply_TC_APPLY_01_HappyAndDryRun`, `TestJournalTransitions_SMApply`, `TestUpgrade_TC_HOST_05_HappyPathWithSnapshot` | none | proved |
| `A14` | `verifying` | `verify_fail` | `rolling_back` | TC-APPLY-07 | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11`, `TestJournalTransitions_SMApply` | none | proved |
| `A15` | `verifying` | `process_killed` | `partial_failed` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A16` | `rolling_back` | `rollback_ok` | `rolled_back` | TC-APPLY-06, TC-APPLY-07, TC-APPLY-11 | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11`, `TestJournalTransitions_SMApply` | none | proved |
| `A17` | `rolling_back` | `rollback_fail` | `partial_failed` | TC-APPLY-08 | `TestApply_RollbackPaths_TC_APPLY_06_07_08_11`, `TestJournalTransitions_SMApply`, `TestUpgrade_TC_APPLY_13_KilledTxAndPartialFailure` | none | proved |
| `A18` | `rolling_back` | `process_killed` | `partial_failed` | no case | none | none | gap |
| `A19` | `committed` | `reset` | `idle` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A20` | `rolled_back` | `reset` | `idle` | no case | `TestJournalTransitions_SMApply` | none | proved |
| `A21r` | `partial_failed` | `rollback_ok` | `partial_failed` | TC-APPLY-18, TC-VERB-29 | `TestKilledRestoreLeavesBrewAndSaysSo` | none | proved |
| `A21` | `partial_failed` | `rollback_ok` | `rolled_back` | TC-APPLY-13, TC-VERB-08, TC-VERB-29, TC-VERB-15 | `TestJournalTransitions_SMApply`, `TestKilledRestoreLeavesBrewAndSaysSo` | none | proved |
| `A22r` | `partial_failed` | `reset` | `partial_failed` | TC-APPLY-19 | `TestKilledRestoreLeavesBrewAndSaysSo` | none | proved |
| `A22` | `partial_failed` | `reset` | `idle` | no case | `TestJournalTransitions_SMApply`, `TestRollback_KilledTx_Caddy_Sudoers_AckReset_TC_APPLY_13_VERB_08` | none | proved |

## Device lifecycle (`sm-device`)

<!-- table: matrix-sm-device | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `D1a` | `planned` | `join_start` | `planned` | TC-DEV-03, TC-VERB-13 | `TestAddDevice_ADR004IsolationRefusal_TC_DEV_03`, `TestSMDevice_AllCases`, `TestVerb_TC_VERB_13_DeviceAdd` | none | proved |
| `D1b` | `planned` | `join_start` | `planned` | no case | `TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7`, `TestSMDevice_LockGuardsAndRemovedD5` | none | proved |
| `D1c` | `planned` | `join_start` | `planned` | TC-DEV-04 | `TestAddDevice_RawSecretOrMissingOpRef_TC_DEV_04`, `TestSMDevice_AllCases` | none | proved |
| `D1d` | `planned` | `join_start` | `joining` | TC-DEV-01, TC-DEV-02, TC-DEV-12, TC-VERB-13 | `TestAddDevice_RunnerpoolHumanGateThenJoin_TC_DEV_02`, `TestVerb_TC_VERB_13_DeviceAdd` | none | proved |
| `D2` | `joining` | `human_gate_hit` | `joining` | TC-DEV-02, TC-VERB-13 | `TestAddDevice_RunnerpoolHumanGateThenJoin_TC_DEV_02`, `TestVerb_TC_VERB_13_DeviceAdd` | none | proved |
| `D3a` | `joining` | `join_ok` | `joined` | TC-DEV-01, TC-DEV-02, TC-VERB-13 | `TestAddDevice_HappyPath_TC_DEV_01`, `TestAddDevice_RunnerpoolHumanGateThenJoin_TC_DEV_02`, `TestSMDevice_AllCases`, `TestVerb_TC_VERB_13_DeviceAdd` | none | proved |
| `D3r` | `joining` | `join_ok` | `joining` | TC-DEV-05 | `TestSMDevice_AllCases` | none | proved |
| `D4` | `joining` | `join_fail` | `planned` | TC-DEV-12 | `TestAddDevice_UnreadyAndPartialRollback_TC_DEV_05_12`, `TestSMDevice_AllCases` | none | proved |
| `D6a` | `joined` | `drain_start` | `joined` | TC-DEV-10, TC-VERB-14 | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11`, `TestSMDevice_AllCases`, `TestVerb_TC_VERB_14_DeviceRemove` | none | proved |
| `D6b` | `joined` | `drain_start` | `joined` | no case | `TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7`, `TestSMDevice_LockGuardsAndRemovedD5` | none | proved |
| `D6c` | `joined` | `drain_start` | `draining` | TC-DEV-06, TC-DEV-08, TC-DEV-09, TC-VERB-14 | `TestRemoveDevice_BusyThenDrained_TC_DEV_06`, `TestRemoveDevice_HumanGateAndResume_TC_DEV_07`, `TestRemoveDevice_RunnerpoolRmFailAfterRevoke_HumanGate` | none | proved |
| `D7` | `draining` | `human_gate_hit` | `draining` | no case | `TestDevice_LockAndHumanGateTransitions_D1b_D6b_D7`, `TestRemoveDevice_HumanGateAndResume_TC_DEV_07`, `TestRemoveDevice_RunnerpoolRmFailAfterRevoke_HumanGate`, `TestSMDevice_LockGuardsAndRemovedD5` | none | proved |
| `D8a` | `draining` | `drain_ready` | `draining` | TC-DEV-06 | `TestRemoveDevice_BusyThenDrained_TC_DEV_06`, `TestVerb_TC_VERB_14_DeviceRemove` | none | proved |
| `D8b` | `draining` | `drain_ready` | `draining` | TC-DEV-08, TC-VERB-14 | none | none | model only |
| `D9a` | `draining` | `revoke_ok` | `removed` | TC-DEV-08, TC-VERB-14 | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11`, `TestRemoveDevice_BusyThenDrained_TC_DEV_06`, `TestRemoveDevice_HumanGateAndResume_TC_DEV_07`, `TestRemoveDevice_RunnerpoolRmFailAfterRevoke_HumanGate`, `TestRemoveDevice_SSHRevokedBeforeTailscale`, `TestVerb_TC_VERB_14_DeviceRemove` | none | proved |
| `D9r` | `draining` | `revoke_ok` | `draining` | TC-DEV-06, TC-DEV-07, TC-VERB-14 | `TestSMDevice_AllCases` | none | proved |
| `D10` | `draining` | `revoke_fail` | `draining` | TC-DEV-09, TC-VERB-14 | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11` | none | proved |
| `D11` | `draining` | `rollback_ok` | `joined` | TC-DEV-09, TC-VERB-14 | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11`, `TestSMDevice_AllCases`, `TestVerb_TC_VERB_14_DeviceRemove` | none | proved |
| `D12` | `removed` | `replan` | `planned` | TC-DEV-08 | `TestRemoveDevice_ArchiveReplanAndRollback_TC_DEV_08_09_10_11`, `TestSMDevice_AllCases` | none | proved |

## Job run state (`sm-run-state`)

<!-- table: matrix-sm-run-state | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `R1` | `waiting` | `loaded` | `scheduled` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R2` | `scheduled` | `has_process` | `running` | not simulated | none | `testOneWordPerRunState` | proved |
| `R3` | `running` | `exit_zero` | `ok` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R4` | `running` | `exit_not_zero` | `failed` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R5` | `ok` | `has_process` | `running` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R6` | `failed` | `has_process` | `running` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R7` | `ok` | `unloaded` | `waiting` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R8` | `failed` | `unloaded` | `waiting` | not simulated | `TestJobRowStateAndAmber` | `testOneWordPerRunState` | proved |
| `R9` | `failed` | `mac_restart` | `scheduled` | not simulated | `TestFailedJobIsNotHealthyAfterARestart` | none | proved |
| `R10` | `ok` | `mac_restart` | `scheduled` | not simulated | `TestFailedJobIsNotHealthyAfterARestart` | none | proved |
| `R11` | `running` | `mac_restart` | `scheduled` | not simulated | `TestFailedJobIsNotHealthyAfterARestart` | none | proved |
| `R12` | `scheduled` | `unloaded` | `waiting` | not simulated | none | none | gap |
| `R13` | `running` | `unloaded` | `waiting` | not simulated | `TestJobIsRemovedAndComesBack` | none | proved |
| `R14` | `running` | `loops` | `failed` | not simulated | `TestCrashLoop` | none | proved |
| `R15` | `failed` | `loop_over` | `running` | not simulated | `TestCrashLoop` | none | proved |

## Apply lock (`sm-lock`)

<!-- table: matrix-sm-lock | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `L1` | `free` | `acquire` | `held` | TC-LOCK-01, TC-LOCK-02, TC-VERB-15 | `TestLock_TwoProcessSIGKILLAndNoChildInherit`, `TestStoreLockAndRecovery` | none | proved |
| `L2` | `held` | `acquire` | `held` | TC-LOCK-01, TC-VERB-16 | `TestApplyRefusedWhileLockHeld`, `TestApply_PreflightRefusals_TC_APPLY_02_03_04_05_12_14`, `TestLock_TwoProcessSIGKILLAndNoChildInherit`, `TestRollback_KilledTx_Caddy_Sudoers_AckReset_TC_APPLY_13_VERB_08`, `TestStoreLockAndRecovery` | none | proved |
| `L3` | `held` | `release` | `free` | TC-LOCK-01, TC-VERB-15, TC-VERB-17 | `TestStoreLockAndRecovery` | none | proved |
| `L4` | `held` | `owner_dies` | `free` | TC-LOCK-02, TC-VERB-15 | `TestLock_TwoProcessSIGKILLAndNoChildInherit` | none | proved |

## Restore phase (`sm-restore-phase`)

<!-- table: matrix-sm-restore-phase | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `P1` | `pending` | `phase_start` | `checking` | not simulated | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `P2` | `pending` | `phase_start` | `pending` | not simulated | `TestSecretsGateBlocksDaemons` | none | proved |
| `P3` | `checking` | `check_ok` | `checking` | not simulated | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `P4` | `checking` | `check_ok` | `done` | not simulated | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `P5` | `checking` | `check_fail` | `acting` | not simulated | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `P6` | `checking` | `check_fail` | `gated` | not simulated | `TestGateWalkResumesFromLastFinishedPhase`, `TestVMTargetSkipsHardwareGates` | none | proved |
| `P7` | `checking` | `check_fail` | `failed` | not simulated | `TestBackupCheckMismatchFailsVerify`, `TestSecretsGateBlocksDaemons` | none | proved |
| `P8` | `acting` | `action_ok` | `checking` | not simulated | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `P9` | `acting` | `action_fail` | `failed` | not simulated | `TestActionFailureRecordsJournalAndReleasesLock` | none | proved |
| `P10` | `gated` | `run_again` | `checking` | not simulated | `TestGateWalkResumesFromLastFinishedPhase` | none | proved |
| `P11` | `failed` | `run_again` | `checking` | not simulated | `TestFailedPhaseResumesOnRunAgain_P11` | none | proved |
| `P12` | `done` | `run_again` | `done` | not simulated | `TestSecurityStepsThatStillHoldLetRestoreGoOn` | none | proved |
| `P13` | `done` | `run_again` | `gated` | not simulated | `TestUndoneSecurityStepBecomesItsGateAgain` | none | proved |
| `P14` | `done` | `run_again` | `failed` | not simulated | `TestSecurityRecheckProbeFailureStops` | none | proved |

## App refresh and stale data (`sm-refresh`)

<!-- table: matrix-sm-refresh | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `F1` | `empty` | `read_start` | `loading` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F2` | `loading` | `read_ok` | `fresh` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F3` | `loading` | `read_fail` | `empty` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F4` | `fresh` | `read_start` | `refreshing` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F5` | `refreshing` | `read_start` | `refreshing` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F6` | `refreshing` | `read_ok` | `fresh` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F7` | `refreshing` | `read_fail` | `stale` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |
| `F8` | `stale` | `read_start` | `refreshing` | not simulated | none | `testAReadMovesThroughEveryPhase` | proved |

## Confirm sheet (`sm-sheet`)

<!-- table: matrix-sm-sheet | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `C1` | `closed` | `open` | `reading` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C2` | `closed` | `open` | `ready` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C3` | `reading` | `preview_ok` | `ready` | not simulated | none | `testApplySheetLoadingStateDisablesConfirmUntilLoaded`, `testEveryMoveOfTheSheet`, `testRollbackSheetDisablesEmptyAndResolvesStepNames` | proved |
| `C4` | `reading` | `preview_ok` | `blocked` | not simulated | none | `testApplySheetLoadingStateDisablesConfirmUntilLoaded`, `testEveryMoveOfTheSheet`, `testRollbackSheetDisablesEmptyAndResolvesStepNames` | proved |
| `C5` | `reading` | `preview_fail` | `blocked` | not simulated | none | `testApplySheetLoadingStateDisablesConfirmUntilLoaded`, `testEveryMoveOfTheSheet`, `testRollbackSheetDisablesEmptyAndResolvesStepNames` | proved |
| `C6` | `ready` | `confirm` | `running` | not simulated | none | `testApplyAndRollbackConfirmationGuards`, `testEveryMoveOfTheSheet` | proved |
| `C7` | `ready` | `cancel` | `closed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C8` | `reading` | `cancel` | `closed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C9` | `blocked` | `cancel` | `closed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C10` | `running` | `run_ok` | `closed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C11` | `running` | `no_answer` | `failed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C12` | `running` | `refused` | `reading` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C13` | `running` | `run_failed` | `failed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C14` | `failed` | `try_again` | `reading` | not simulated | none | `testEveryMoveOfTheSheet` | proved |
| `C15` | `failed` | `cancel` | `closed` | not simulated | none | `testEveryMoveOfTheSheet` | proved |

## Hand to agent (`sm-handoff`)

<!-- table: matrix-sm-handoff | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `W13a` | `none` | `resume` | `with_agent` | TC-HAND-66, TC-HAND-102, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13b` | `none` | `resume` | `no_news` | TC-HAND-67 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13c` | `none` | `resume` | `failed_again` | TC-HAND-68, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13d` | `none` | `resume` | `fixed` | TC-HAND-69, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13e` | `none` | `resume` | `not_sent` | TC-HAND-70 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13j` | `none` | `resume` | `with_agent` | TC-HAND-93, TC-HAND-94 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13k` | `none` | `resume` | `not_sent` | TC-HAND-95 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13f` | `none` | `resume` | `not_sure` | TC-HAND-71 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13g` | `none` | `resume` | `not_sure` | TC-HAND-72, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13i` | `none` | `resume` | `no_news` | TC-HAND-87 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W13h` | `none` | `resume` | `none` | TC-HAND-73, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W14` | `none` | `request` | `none` | TC-HAND-07, TC-VERB-21 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W1` | `none` | `request` | `asking` | TC-HAND-01, TC-HAND-02, TC-HAND-03, TC-HAND-04, TC-HAND-05, TC-HAND-73, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W2a` | `asking` | `cancel` | `failed_again` | TC-HAND-25 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W2b` | `asking` | `cancel` | `no_news` | TC-HAND-18 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W2c` | `asking` | `cancel` | `asking` | TC-HAND-75 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W2` | `asking` | `cancel` | `none` | TC-HAND-01 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W3` | `asking` | `confirm` | `sending` | TC-HAND-02, TC-HAND-03, TC-HAND-04, TC-HAND-05, TC-HAND-26, TC-HAND-27, TC-HAND-28, TC-HAND-29, TC-HAND-30, TC-HAND-38, TC-HAND-103, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W15a` | `asking` | `run_ok` | `fixed` | TC-HAND-37 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W15b` | `asking` | `run_ok` | `none` | TC-HAND-36 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W16` | `asking` | `run_failed` | `asking` | TC-HAND-38 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W17` | `asking` | `ok_without_run` | `asking` | TC-HAND-39 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W18` | `asking` | `packet_taken` | `asking` | TC-HAND-39 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W19a` | `asking` | `job_gone` | `asking` | TC-HAND-41 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W19b` | `asking` | `job_gone` | `none` | TC-HAND-40 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W61a` | `asking` | `dismiss` | `asking` | TC-HAND-76 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W61b` | `asking` | `dismiss` | `none` | TC-HAND-75 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W4a` | `sending` | `write_fail` | `with_agent` | TC-HAND-88 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W4` | `sending` | `write_fail` | `not_sent` | TC-HAND-03 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W5a` | `sending` | `send_fail` | `with_agent` | TC-HAND-89 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W5` | `sending` | `send_fail` | `not_sent` | TC-HAND-04, TC-HAND-26, TC-HAND-28 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W6` | `sending` | `send_ok` | `with_agent` | TC-HAND-02, TC-HAND-03, TC-HAND-30, TC-HAND-42, TC-HAND-43, TC-HAND-103 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W10a` | `sending` | `send_timeout` | `with_agent` | TC-HAND-90 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W10` | `sending` | `send_timeout` | `not_sure` | TC-HAND-05, TC-HAND-27, TC-HAND-29 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W20` | `sending` | `packet_taken` | `sending` | TC-HAND-42, TC-HAND-88, TC-HAND-89, TC-HAND-90 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W21` | `sending` | `run_ok` | `sending` | TC-HAND-43 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W22` | `sending` | `run_failed` | `sending` | TC-HAND-42 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W23` | `sending` | `ok_without_run` | `sending` | TC-HAND-43 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W24` | `sending` | `job_gone` | `sending` | TC-HAND-43 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W7` | `not_sent` | `confirm` | `sending` | TC-HAND-03 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W8a` | `not_sent` | `cancel` | `failed_again` | TC-HAND-26, TC-HAND-91 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W8b` | `not_sent` | `cancel` | `no_news` | TC-HAND-28 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W8c` | `not_sent` | `cancel` | `not_sent` | TC-HAND-77 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W8` | `not_sent` | `cancel` | `none` | TC-HAND-04, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W25a` | `not_sent` | `packet_taken` | `not_sent` | TC-HAND-91 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W25b` | `not_sent` | `packet_taken` | `with_agent` | TC-HAND-44 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W26a` | `not_sent` | `run_ok` | `fixed` | TC-HAND-46 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W26b` | `not_sent` | `run_ok` | `none` | TC-HAND-45, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W27` | `not_sent` | `run_failed` | `not_sent` | TC-HAND-47 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W28` | `not_sent` | `ok_without_run` | `not_sent` | TC-HAND-47 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W29a` | `not_sent` | `job_gone` | `not_sent` | TC-HAND-49 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W29b` | `not_sent` | `job_gone` | `none` | TC-HAND-48, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W62a` | `not_sent` | `dismiss` | `not_sent` | TC-HAND-78 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W62b` | `not_sent` | `dismiss` | `none` | TC-HAND-77, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W11a` | `not_sure` | `cancel` | `failed_again` | TC-HAND-27 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W11b` | `not_sure` | `cancel` | `no_news` | TC-HAND-29 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W11` | `not_sure` | `cancel` | `no_news` | TC-HAND-06 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W12` | `not_sure` | `confirm` | `not_sure` | TC-HAND-05 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W30a` | `not_sure` | `packet_taken` | `not_sure` | TC-HAND-92 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W30b` | `not_sure` | `packet_taken` | `with_agent` | TC-HAND-50, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W31` | `not_sure` | `run_ok` | `fixed` | TC-HAND-51 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W32a` | `not_sure` | `run_failed` | `not_sure` | TC-HAND-53 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W32b` | `not_sure` | `run_failed` | `failed_again` | TC-HAND-52 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W33` | `not_sure` | `ok_without_run` | `not_sure` | TC-HAND-54 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W34a` | `not_sure` | `time_up` | `not_sure` | TC-HAND-57 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W34b` | `not_sure` | `time_up` | `not_sure` | TC-HAND-56 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W34d` | `not_sure` | `time_up` | `failed_again` | TC-HAND-92 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W34c` | `not_sure` | `time_up` | `no_news` | TC-HAND-55 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W35a` | `not_sure` | `job_gone` | `not_sure` | TC-HAND-59 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W35b` | `not_sure` | `job_gone` | `none` | TC-HAND-58 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W63a` | `not_sure` | `dismiss` | `not_sure` | TC-HAND-80 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W63b` | `not_sure` | `dismiss` | `none` | TC-HAND-79, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W36` | `with_agent` | `request` | `with_agent` | TC-HAND-08 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W37` | `with_agent` | `packet_taken` | `with_agent` | TC-HAND-09, TC-HAND-98 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W38` | `with_agent` | `run_ok` | `fixed` | TC-HAND-09, TC-HAND-98, TC-VERB-20, TC-VERB-21, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W39a` | `with_agent` | `run_failed` | `with_agent` | TC-HAND-11 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W39c` | `with_agent` | `run_failed` | `with_agent` | TC-HAND-42, TC-HAND-96, TC-HAND-97, TC-HAND-98, TC-HAND-103, TC-HAND-104 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W39b` | `with_agent` | `run_failed` | `failed_again` | TC-HAND-10, TC-HAND-99, TC-VERB-20, TC-VERB-21 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W40` | `with_agent` | `ok_without_run` | `with_agent` | TC-HAND-12, TC-HAND-102 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W41a` | `with_agent` | `time_up` | `with_agent` | TC-HAND-15, TC-HAND-101 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W41b` | `with_agent` | `time_up` | `with_agent` | TC-HAND-14, TC-HAND-100 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W41d` | `with_agent` | `time_up` | `failed_again` | TC-HAND-97, TC-HAND-102, TC-HAND-104 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W41c` | `with_agent` | `time_up` | `no_news` | TC-HAND-13 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W42a` | `with_agent` | `job_gone` | `with_agent` | TC-HAND-17 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W42b` | `with_agent` | `job_gone` | `none` | TC-HAND-16 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W43r` | `no_news` | `request` | `no_news` | TC-HAND-85 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W43` | `no_news` | `request` | `asking` | TC-HAND-18, TC-HAND-28, TC-HAND-29 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W44` | `no_news` | `packet_taken` | `no_news` | TC-HAND-18 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W45` | `no_news` | `run_ok` | `fixed` | TC-HAND-19 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W46a` | `no_news` | `run_failed` | `no_news` | TC-HAND-21 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W46b` | `no_news` | `run_failed` | `failed_again` | TC-HAND-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W47` | `no_news` | `ok_without_run` | `no_news` | TC-HAND-22 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W48a` | `no_news` | `job_gone` | `no_news` | TC-HAND-24 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W48b` | `no_news` | `job_gone` | `none` | TC-HAND-23, TC-VERB-23 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W64a` | `no_news` | `dismiss` | `no_news` | TC-HAND-82 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W64b` | `no_news` | `dismiss` | `none` | TC-HAND-81 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W49r` | `failed_again` | `request` | `failed_again` | TC-HAND-86 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W49` | `failed_again` | `request` | `asking` | TC-HAND-25, TC-HAND-26, TC-HAND-27, TC-HAND-30, TC-HAND-103, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W50` | `failed_again` | `packet_taken` | `failed_again` | TC-HAND-31, TC-HAND-104 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W51` | `failed_again` | `run_ok` | `fixed` | TC-HAND-32 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W52` | `failed_again` | `run_failed` | `failed_again` | TC-HAND-31 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W53` | `failed_again` | `ok_without_run` | `failed_again` | TC-HAND-33 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W54a` | `failed_again` | `job_gone` | `failed_again` | TC-HAND-35 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W54b` | `failed_again` | `job_gone` | `none` | TC-HAND-34 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W65a` | `failed_again` | `dismiss` | `failed_again` | TC-HAND-84 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W65b` | `failed_again` | `dismiss` | `none` | TC-HAND-83 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W55` | `fixed` | `packet_taken` | `fixed` | TC-HAND-60 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W56` | `fixed` | `run_ok` | `fixed` | TC-HAND-60 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W57` | `fixed` | `run_failed` | `failed_again` | TC-HAND-61 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W58` | `fixed` | `ok_without_run` | `fixed` | TC-HAND-62 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W59a` | `fixed` | `time_up` | `fixed` | TC-HAND-63 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W59b` | `fixed` | `time_up` | `none` | TC-HAND-60, TC-VERB-20 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W60a` | `fixed` | `job_gone` | `fixed` | TC-HAND-65 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |
| `W60b` | `fixed` | `job_gone` | `none` | TC-HAND-64 | none | `testEveryMoveIsTheOneOfTheDocs` | proved |

## Node (`sm-node`)

<!-- table: matrix-sm-node | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `N1` | `unread` | `mark_isolated` | `isolated` | TC-NODE-15, TC-NODE-35 | `TestAirIsolatedNodeNeverRead`, `TestIsolatedNodeIsNeverRead` | none | proved |
| `N2a` | `unread` | `resume` | `up` | TC-NODE-29, TC-VERB-18 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N2b` | `unread` | `resume` | `away` | TC-NODE-28, TC-VERB-18 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N2c` | `unread` | `resume` | `old` | TC-NODE-27, TC-VERB-18 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N2d` | `unread` | `resume` | `refused` | TC-NODE-26, TC-VERB-18 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N2e` | `unread` | `resume` | `unread` | TC-NODE-02 | `TestUnusableNodeFileIsUnread` | none | proved |
| `N3` | `unread` | `read_start` | `unread` | TC-NODE-01, TC-NODE-02 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N4` | `unread` | `read_ok` | `up` | TC-NODE-01 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N5a` | `unread` | `no_answer` | `away` | TC-NODE-02, TC-NODE-36 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N5b` | `unread` | `no_answer` | `old` | TC-NODE-32 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N5c` | `unread` | `no_answer` | `old` | TC-NODE-22, TC-NODE-37 | `TestAirAsleepOrInTrouble`, `TestAirConnectUnreachableGivesOldAndDoesNotStay`, `TestAirNoAnswerRechecksHub`, `TestMiniDoesNotAnswerAfterEveryState` | none | proved |
| `N6` | `unread` | `denied` | `refused` | TC-NODE-23 | `TestAirRefusedAfterEveryState`, `TestHubRefusedAfterEveryState` | none | proved |
| `N7a` | `unread` | `action_request` | `unread` | TC-NODE-11 | none | none | model only |
| `N7b` | `unread` | `action_request` | `unread` | TC-NODE-24 | none | none | model only |
| `N8` | `up` | `read_start` | `up` | TC-NODE-10 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N9` | `up` | `read_ok` | `up` | TC-NODE-10, TC-VERB-18 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N10a` | `up` | `no_answer` | `away` | TC-NODE-03, TC-NODE-30, TC-VERB-18 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N10b` | `up` | `no_answer` | `old` | TC-NODE-31 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N10c` | `up` | `no_answer` | `old` | TC-NODE-04, TC-NODE-07, TC-NODE-29, TC-VERB-18 | `TestAirAsleepOrInTrouble`, `TestAirConnectUnreachableGivesOldAndDoesNotStay`, `TestAirNoAnswerRechecksHub`, `TestMiniDoesNotAnswerAfterEveryState` | none | proved |
| `N11` | `up` | `denied` | `refused` | TC-NODE-08, TC-VERB-18 | `TestAirRefusedAfterEveryState`, `TestHubRefusedAfterEveryState` | none | proved |
| `N12a` | `up` | `action_request` | `up` | TC-NODE-10 | none | none | model only |
| `N12b` | `up` | `action_request` | `up` | TC-NODE-01 | none | none | model only |
| `N13` | `away` | `read_start` | `away` | TC-NODE-13 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N14` | `away` | `read_ok` | `up` | TC-NODE-03 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N15a` | `away` | `no_answer` | `away` | TC-NODE-03, TC-NODE-36 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N15b` | `away` | `no_answer` | `away` | TC-NODE-28, TC-VERB-18 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N15c` | `away` | `no_answer` | `old` | TC-NODE-05 | `TestAirAsleepOrInTrouble`, `TestAirConnectUnreachableGivesOldAndDoesNotStay`, `TestAirNoAnswerRechecksHub`, `TestMiniDoesNotAnswerAfterEveryState` | none | proved |
| `N16` | `away` | `denied` | `refused` | TC-NODE-21 | `TestAirRefusedAfterEveryState`, `TestHubRefusedAfterEveryState` | none | proved |
| `N17` | `away` | `action_request` | `away` | TC-NODE-13 | none | none | model only |
| `N18` | `old` | `read_start` | `old` | TC-NODE-22 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N19` | `old` | `read_ok` | `up` | TC-NODE-07 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N20a` | `old` | `no_answer` | `away` | TC-NODE-06 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N20b` | `old` | `no_answer` | `old` | TC-NODE-27, TC-NODE-33, TC-VERB-18 | `TestAirAsleepOrInTrouble`, `TestAirNoAnswerRechecksHub` | none | proved |
| `N20c` | `old` | `no_answer` | `old` | TC-NODE-07 | `TestAirAsleepOrInTrouble`, `TestAirConnectUnreachableGivesOldAndDoesNotStay`, `TestAirNoAnswerRechecksHub`, `TestMiniDoesNotAnswerAfterEveryState` | none | proved |
| `N21` | `old` | `denied` | `refused` | TC-NODE-22 | `TestAirRefusedAfterEveryState`, `TestHubRefusedAfterEveryState` | none | proved |
| `N22a` | `old` | `action_request` | `old` | TC-NODE-12 | none | none | model only |
| `N22b` | `old` | `action_request` | `old` | TC-NODE-25 | none | none | model only |
| `N23` | `refused` | `read_start` | `refused` | TC-NODE-08, TC-NODE-26 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N24` | `refused` | `read_ok` | `up` | TC-NODE-09 | `TestAirAnswersAfterEveryState`, `TestMiniAnswersAfterEveryState` | none | proved |
| `N25` | `refused` | `no_answer` | `refused` | TC-NODE-08, TC-NODE-26, TC-VERB-18 | `TestAirAsleepOrInTrouble`, `TestAirConnectUnreachableGivesOldAndDoesNotStay`, `TestAirNoAnswerRechecksHub`, `TestMiniDoesNotAnswerAfterEveryState` | none | proved |
| `N26` | `refused` | `denied` | `refused` | TC-NODE-09 | `TestAirRefusedAfterEveryState`, `TestHubRefusedAfterEveryState` | none | proved |
| `N27` | `refused` | `action_request` | `refused` | TC-NODE-14 | none | none | model only |
| `N28a` | `isolated` | `read_start` | `isolated` | TC-NODE-15 | `TestAirIsolatedNodeNeverRead`, `TestIsolatedNodeIsNeverRead` | none | proved |
| `N29a` | `isolated` | `watch_ok` | `isolated` | TC-NODE-16 | `TestWatchAnswers` | none | proved |
| `N29b` | `isolated` | `watch_ok` | `isolated` | TC-NODE-17 | `TestWatchAnswers` | none | proved |
| `N30` | `isolated` | `watch_fail` | `isolated` | TC-NODE-18 | `TestWatchNoAnswerKeepsTheLastWord` | none | proved |
| `N31a` | `isolated` | `watch_denied` | `isolated` | TC-NODE-34 | `TestWatchNoAnswerKeepsTheLastWord` | none | proved |
| `N32` | `isolated` | `action_request` | `isolated` | TC-NODE-19 | none | none | model only |

## First start (`sm-setup`)

<!-- table: matrix-sm-setup | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `S1c` | `welcome` | `resume` | `watching` | TC-SETUP-29, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S1e` | `welcome` | `resume` | `leaving` | TC-SETUP-31, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S1d` | `welcome` | `resume` | `managing` | TC-SETUP-30, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S1h` | `welcome` | `resume` | `watching` | TC-SETUP-41, TC-VERB-25 | none | none | model only |
| `S1i` | `welcome` | `resume` | `watching` | TC-SETUP-40, TC-VERB-25 | none | none | model only |
| `S1f` | `welcome` | `resume` | `welcome` | TC-SETUP-33, TC-VERB-25 | none | none | model only |
| `S1g` | `welcome` | `resume` | `welcome` | TC-SETUP-32, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S2` | `welcome` | `look` | `scanning` | TC-SETUP-01, TC-SETUP-04, TC-SETUP-05, TC-SETUP-06, TC-SETUP-07, TC-SETUP-25, TC-SETUP-26, TC-SETUP-48, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S37` | `welcome` | `show_sample` | `sample` | TC-SETUP-47, TC-SETUP-48, TC-VERB-25 | none | none | model only |
| `S38` | `sample` | `leave_sample` | `welcome` | TC-SETUP-47, TC-SETUP-48, TC-VERB-25 | none | none | model only |
| `S3a` | `welcome` | `bring_profile` | `welcome` | TC-SETUP-25, TC-VERB-25 | none | none | model only |
| `S3b` | `welcome` | `bring_profile` | `welcome` | TC-SETUP-26, TC-VERB-25 | none | none | model only |
| `S4a` | `scanning` | `scan_slow` | `watching` | TC-SETUP-04, TC-VERB-25 | none | none | model only |
| `S4b` | `scanning` | `scan_slow` | `scanning` | TC-SETUP-05, TC-SETUP-06, TC-VERB-25 | none | none | model only |
| `S5` | `scanning` | `scan_ok` | `watching` | TC-SETUP-01, TC-SETUP-05, TC-SETUP-07, TC-SETUP-25, TC-SETUP-48, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S6` | `scanning` | `scan_fail` | `welcome` | TC-SETUP-06, TC-SETUP-07, TC-VERB-25 | none | none | model only |
| `S46` | `watching` | `bring_profile` | `watching` | TC-SETUP-59 | none | none | model only |
| `S27a` | `watching` | `bring_profile` | `watching` | TC-SETUP-27, TC-VERB-25 | none | none | model only |
| `S27b` | `watching` | `bring_profile` | `watching` | TC-SETUP-45, TC-VERB-25 | none | none | model only |
| `S47` | `managing` | `bring_profile` | `managing` | TC-SETUP-60 | none | none | model only |
| `S28a` | `managing` | `bring_profile` | `managing` | TC-SETUP-44, TC-VERB-25 | none | none | model only |
| `S28b` | `managing` | `bring_profile` | `managing` | TC-SETUP-28, TC-VERB-25 | none | none | model only |
| `S29` | `watching` | `rename` | `watching` | TC-SETUP-03, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S30` | `managing` | `rename` | `managing` | TC-SETUP-36, TC-VERB-25 | none | none | model only |
| `S31` | `watching` | `show_groups` | `trying` | TC-SETUP-02, TC-SETUP-08, TC-SETUP-09, TC-SETUP-11, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S32` | `managing` | `show_groups` | `trying` | TC-SETUP-12, TC-SETUP-13, TC-SETUP-43, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S33a` | `trying` | `take_groups` | `managing` | TC-SETUP-12, TC-VERB-25 | none | none | model only |
| `S33b` | `trying` | `take_groups` | `watching` | TC-SETUP-02, TC-SETUP-11, TC-SETUP-43, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S34a` | `trying` | `stop` | `managing` | TC-SETUP-13, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S34b` | `trying` | `stop` | `watching` | TC-SETUP-08, TC-SETUP-09, TC-VERB-25 | none | none | model only |
| `S35` | `watching` | `leave_groups` | `watching` | TC-SETUP-10, TC-SETUP-11, TC-VERB-25 | none | none | model only |
| `S36` | `managing` | `leave_groups` | `managing` | TC-SETUP-36, TC-VERB-25 | none | none | model only |
| `S39` | `watching` | `leave_machine_row` | `watching` | TC-SETUP-50, TC-VERB-25 | none | none | model only |
| `S40` | `managing` | `leave_machine_row` | `managing` | TC-SETUP-51, TC-VERB-25 | none | none | model only |
| `S41` | `watching` | `login_on` | `watching` | TC-SETUP-52, TC-SETUP-54, TC-SETUP-55, TC-VERB-25 | none | none | model only |
| `S42` | `managing` | `login_on` | `managing` | TC-SETUP-53, TC-VERB-25 | none | none | model only |
| `S43` | `watching` | `login_off` | `watching` | TC-SETUP-54, TC-VERB-25 | none | none | model only |
| `S44` | `managing` | `login_off` | `managing` | TC-SETUP-53, TC-VERB-25 | none | none | model only |
| `S16` | `watching` | `save_profile_file` | `watching` | TC-SETUP-23, TC-VERB-25 | none | none | model only |
| `S17a` | `watching` | `allow_changes` | `watching` | TC-SETUP-15, TC-VERB-25 | none | none | model only |
| `S17b` | `watching` | `allow_changes` | `managing` | TC-SETUP-14, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S18` | `watching` | `leave` | `leaving` | TC-SETUP-19, TC-SETUP-22, TC-SETUP-57, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S20` | `managing` | `save_profile_file` | `managing` | TC-SETUP-24, TC-VERB-25 | none | none | model only |
| `S21a` | `managing` | `allow_changes` | `watching` | TC-SETUP-42, TC-VERB-25 | none | none | model only |
| `S21` | `managing` | `allow_changes` | `managing` | TC-SETUP-14, TC-VERB-25 | none | none | model only |
| `S22a` | `managing` | `only_look` | `managing` | TC-SETUP-17, TC-VERB-25 | none | none | model only |
| `S22b` | `managing` | `only_look` | `watching` | TC-SETUP-16, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S23a` | `managing` | `leave` | `managing` | TC-SETUP-18, TC-VERB-25 | none | none | model only |
| `S23b` | `managing` | `leave` | `leaving` | TC-SETUP-20, TC-SETUP-21, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S24c` | `leaving` | `stop` | `welcome` | TC-SETUP-37, TC-VERB-25 | none | none | model only |
| `S24d` | `leaving` | `stop` | `managing` | TC-SETUP-39, TC-VERB-25 | none | none | model only |
| `S24e` | `leaving` | `stop` | `watching` | TC-SETUP-38, TC-VERB-25 | none | none | model only |
| `S24a` | `leaving` | `stop` | `managing` | TC-SETUP-20, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S24b` | `leaving` | `stop` | `watching` | TC-SETUP-19, TC-VERB-25 | none | none | model only |
| `S25` | `leaving` | `leave_ok` | `left` | TC-SETUP-21, TC-SETUP-22, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S26` | `leaving` | `leave_fail` | `leaving` | TC-SETUP-22, TC-SETUP-37, TC-SETUP-38, TC-SETUP-39, TC-SETUP-57, TC-VERB-24, TC-VERB-25 | none | none | model only |
| `S45` | `leaving` | `leave_there` | `left` | TC-SETUP-57, TC-VERB-25 | none | none | model only |

## Add a machine (`sm-add`)

<!-- table: matrix-sm-add | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `M1` | `closed` | `open` | `address` | TC-ADD-01, TC-VERB-28 | none | none | model only |
| `M2` | `address` | `ask` | `asking` | TC-ADD-01, TC-ADD-02, TC-ADD-03, TC-ADD-04, TC-ADD-05, TC-ADD-09, TC-ADD-26, TC-VERB-28 | none | none | model only |
| `M3a` | `asking` | `known_kind` | `address` | TC-ADD-04, TC-VERB-28 | none | none | model only |
| `M3b` | `asking` | `known_kind` | `needs` | TC-ADD-01, TC-ADD-09, TC-VERB-28 | none | none | model only |
| `M19` | `asking` | `other_kind` | `address` | TC-ADD-26, TC-VERB-28 | none | none | model only |
| `M4` | `asking` | `other_kind` | `ready` | TC-ADD-05, TC-VERB-28 | none | none | model only |
| `M5` | `asking` | `no_name` | `address` | TC-ADD-02, TC-VERB-28 | none | none | model only |
| `M6` | `asking` | `no_answer` | `address` | TC-ADD-03, TC-VERB-28 | none | none | model only |
| `M7` | `needs` | `check` | `checking` | TC-ADD-01, TC-ADD-06, TC-ADD-07, TC-ADD-22, TC-ADD-23, TC-ADD-27, TC-ADD-29, TC-VERB-28 | none | none | model only |
| `M20` | `needs` | `up_or_down` | `closed` | TC-ADD-27, TC-VERB-28 | none | none | model only |
| `M8` | `needs` | `up_or_down` | `ready` | TC-ADD-08, TC-ADD-21, TC-ADD-31, TC-VERB-28 | none | none | model only |
| `M21` | `needs` | `back` | `closed` | TC-ADD-28, TC-VERB-28 | none | none | model only |
| `M9` | `needs` | `back` | `address` | TC-ADD-09, TC-ADD-30, TC-VERB-28 | none | none | model only |
| `M10a` | `checking` | `check_ok` | `closed` | TC-ADD-22, TC-VERB-28 | none | none | model only |
| `M10b` | `checking` | `check_ok` | `ready` | TC-ADD-01, TC-ADD-06, TC-VERB-28 | none | none | model only |
| `M11` | `checking` | `denied` | `needs` | TC-ADD-06, TC-ADD-23, TC-VERB-28 | none | none | model only |
| `M12` | `checking` | `no_answer` | `needs` | TC-ADD-07, TC-VERB-28 | none | none | model only |
| `M16a` | `checking` | `script_wrong` | `needs` | TC-ADD-17 | none | none | model only |
| `M16b` | `checking` | `script_wrong` | `needs` | TC-ADD-18 | none | none | model only |
| `M16c` | `checking` | `script_wrong` | `needs` | TC-ADD-19, TC-VERB-28 | none | none | model only |
| `M17` | `checking` | `not_held` | `needs` | TC-ADD-20, TC-ADD-21, TC-ADD-27, TC-VERB-28 | none | none | model only |
| `M18` | `closed` | `repair` | `needs` | TC-ADD-22, TC-ADD-23, TC-ADD-24, TC-ADD-27, TC-ADD-28, TC-ADD-29, TC-VERB-28 | none | none | model only |
| `M13` | `ready` | `add` | `closed` | TC-ADD-01, TC-VERB-28 | none | none | model only |
| `M24` | `ready` | `add` | `closed` | TC-ADD-05, TC-ADD-08, TC-ADD-21, TC-VERB-28 | none | none | model only |
| `M14` | `ready` | `back` | `address` | TC-ADD-10, TC-VERB-28 | none | none | model only |
| `M15a` | `address` | `cancel` | `closed` | TC-ADD-10, TC-VERB-28 | none | none | model only |
| `M15b` | `asking` | `cancel` | `closed` | TC-ADD-11, TC-VERB-28 | none | none | model only |
| `M22` | `needs` | `cancel` | `closed` | TC-ADD-24, TC-VERB-28 | none | none | model only |
| `M23` | `checking` | `cancel` | `closed` | TC-ADD-29, TC-VERB-28 | none | none | model only |
| `M15c` | `needs` | `cancel` | `closed` | TC-ADD-12, TC-VERB-28 | none | none | model only |
| `M15d` | `checking` | `cancel` | `closed` | TC-ADD-13, TC-VERB-28 | none | none | model only |
| `M15e` | `ready` | `cancel` | `closed` | TC-ADD-14, TC-VERB-28 | none | none | model only |

## A thing at home (`sm-thing`)

<!-- table: matrix-sm-thing | source: sim/trace.py, STATE-MACHINES.md and the test files -->
| ID | From | Event | To | Simulator case | Go test | Swift test | Verdict |
|---|---|---|---|---|---|---|---|
| `T1` | `not_seen` | `answers` | `seen` | TC-THING-01, TC-THING-02, TC-THING-16, TC-VERB-30 | none | none | model only |
| `T2` | `seen` | `says_what` | `known` | TC-THING-01, TC-VERB-30 | none | none | model only |
| `T20` | `seen` | `told` | `known` | TC-THING-30, TC-THING-31, TC-VERB-30 | none | none | model only |
| `T3` | `seen` | `silent` | `not_seen` | TC-THING-02, TC-VERB-30 | none | none | model only |
| `T19a` | `known` | `answers` | `known` | TC-THING-28, TC-VERB-30 | none | none | model only |
| `T4` | `known` | `numbers` | `read` | TC-THING-01, TC-THING-12, TC-VERB-30 | none | none | model only |
| `T5` | `known` | `cable` | `linked` | TC-THING-03, TC-THING-04, TC-THING-29, TC-VERB-30 | none | none | model only |
| `T6` | `read` | `numbers` | `read` | TC-THING-05, TC-VERB-30 | none | none | model only |
| `T7` | `read` | `cable` | `linked` | TC-THING-01, TC-VERB-30 | none | none | model only |
| `T19b` | `linked` | `answers` | `linked` | TC-THING-29, TC-VERB-30 | none | none | model only |
| `T8` | `linked` | `numbers` | `linked` | TC-THING-04, TC-VERB-30 | none | none | model only |
| `T9a` | `linked` | `cable_gone` | `read` | TC-THING-06, TC-VERB-30 | none | none | model only |
| `T9b` | `linked` | `cable_gone` | `known` | TC-THING-07, TC-VERB-30 | none | none | model only |
| `T10a` | `known` | `silent` | `old` | TC-THING-08, TC-THING-31, TC-VERB-30 | none | none | model only |
| `T10b` | `read` | `silent` | `old` | TC-THING-09, TC-VERB-30 | none | none | model only |
| `T10c` | `linked` | `silent` | `old` | TC-THING-10, TC-VERB-30 | none | none | model only |
| `T11` | `old` | `answers` | `known` | TC-THING-11, TC-THING-12, TC-THING-31, TC-VERB-30 | none | none | model only |
| `T12` | `old` | `silent` | `old` | TC-THING-10, TC-VERB-30 | none | none | model only |
| `T13` | `old` | `too_long` | `gone` | TC-THING-13, TC-VERB-30 | none | none | model only |
| `T14` | `gone` | `answers` | `known` | TC-THING-14, TC-VERB-30 | none | none | model only |
| `T15` | `gone` | `remove` | `not_seen` | TC-THING-15, TC-THING-16, TC-VERB-30 | none | none | model only |
| `T16a` | `seen` | `not_mine` | `not_ours` | TC-THING-17, TC-VERB-30 | none | none | model only |
| `T16b` | `known` | `not_mine` | `not_ours` | TC-THING-18, TC-VERB-30 | none | none | model only |
| `T16c` | `read` | `not_mine` | `not_ours` | TC-THING-19, TC-VERB-30 | none | none | model only |
| `T16d` | `linked` | `not_mine` | `not_ours` | TC-THING-20, TC-VERB-30 | none | none | model only |
| `T16e` | `old` | `not_mine` | `not_ours` | TC-THING-21, TC-VERB-30 | none | none | model only |
| `T16f` | `gone` | `not_mine` | `not_ours` | TC-THING-22, TC-VERB-30 | none | none | model only |
| `T17` | `not_ours` | `answers` | `not_ours` | TC-THING-20, TC-VERB-30 | none | none | model only |
| `T18` | `not_ours` | `mine` | `seen` | TC-THING-23, TC-VERB-30 | none | none | model only |

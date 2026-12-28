# Admission Intake, Document Checklist & Merit-List Builder

A free, offline tool for running one admission season: applications taken in against a document checklist, a merit list built from the marks and weights you set, seats allotted in rounds (open seats and seats set aside by category), waiting lists, and offer and confirmation letters, with every step kept in an append-only admissions log.

Part of **Open MSME**, open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

## What it does

- **A configurable admission form.** Set the programmes and seats, the categories with seats set aside (a quota, reservation, sibling or staff-ward seat), the document checklist, the merit criteria and weights, ordered tie-breakers, extra form fields and a note for every offer letter. Names typed two ways ("Class 11 Science" / "class11 science") are refused.
- **Document checklist.** Each document is *received*, *verified* against the original, or *not accepted* with a reason. An application is complete only when every required document is **verified** and every criterion has a mark.
- **Merit list.** Score = Σ weight × (marks ÷ maximum marks), held as an exact fraction (`math/big.Rat`) and shown to 3 decimals (half away from zero). Marks are typed as decimals with at most two places and stored as integer hundredths. Equal scores go through your tie-breakers in order (higher mark in one criterion, older or younger first, received earlier); a tie none of them settles is placed by application number and flagged. Incomplete applications are listed separately with every reason.
- **Seat allotment in rounds.** Merit order; for each preference in turn the applicant takes an open seat if one is left, otherwise a seat set aside for the category counted for them. Optionally per programme, set-aside seats no remaining category applicant wants are offered on open merit and the round is worked again. Offers already issued stand. Each round stores the set-up and merit list it used.
- **Waiting lists** per programme, in merit order, with the pools each applicant can take.
- **Offer and confirmation letters**, written from the round's own record, printable.
- **Admissions register**: every application with where it stands now (CSV export), plus the full log in order. There is no edit and no delete; a correction is a new entry that names the one it replaces.

### How it avoids a wrong or falsely reassuring answer

| Risk | What the tool does | Test |
| --- | --- | --- |
| An unverified document, a rejected one, or a blank mark lets an applicant rank (a blank read as zero) | Only *verified* counts; blank marks are missing, not zero; reasons listed | `TestReceivedIsNotVerifiedAndBlankIsNotZero` |
| Raw marks from boards with different maximums compared (520/600 above 450/500) | Every mark stored with its maximum, compared as a share | `TestMarksAreComparedAsShareOfTheirOwnMaximum`, `TestParseMarkIsExact` |
| Rounding hides an order, or a tie is settled silently by entry order | Exact rational ranking; each tie says which rule settled it; unsettled ties flagged and warned when they decide a seat | `TestExactRankingAndVisibleTies`, `TestTieBreakersInOrder` |
| A category claim counted without proof, typed two ways, or a top category applicant using up a set-aside seat; vacant set-aside seats hidden | Categories are picked from the list and validated server-side; a claim needs its certificate verified; open seats first; vacancies reported with reason; the conversion to open merit runs until nothing changes; a set-aside seat held on a claim that is no longer counted is warned | `TestCategoryClaimNeedsVerifiedCertificate`, `TestOpenSeatsFirstThenSetAside`, `TestVacantSetAsideIsReportedOrConverted`, `TestConvertingSeatsRunsUntilNothingChanges`, `TestCategorySeatHolderWhoseClaimLapsesIsWarned` |
| One child applies twice (paper and WhatsApp) and holds two places | Same name however typed, or same birth date and phone, blocks the round until withdrawn or confirmed as different people. A shared phone alone does not (siblings). Vowel signs in Indian scripts are kept, so कमल and कमला stay two names | `TestPossibleDuplicatesBlockTheRound`, `TestNamesInIndianScriptsKeepTheirVowelSigns` |
| A later round, a correction, a late applicant or a changed weight rewrites an issued offer or its letter | Offers are never taken back; rounds snapshot their set-up and merit list; letters read the snapshot; applicants now ranked above an offer holder are named; a set-up change lists who it moves and needs confirming; removing a programme or category that holds offers is refused | `TestIssuedOffersStandAndLaterChangesAreFlagged`, `TestRemovingAProgrammeWithAnOfferIsBlocked`, `TestNoInversionWarningForWhoeverGetsTheFreedSeat`, `TestWholeSeasonThroughTheAPI` |

Also tested: replay gives the same answer after a save and reload, and the later correction wins (`TestReplayIsDeterministicAcrossSaveAndLoad`); a damaged, empty, cut-off or renumbered data file is refused rather than opened as a new intake (`TestDamagedFilesAreRefused`); a refused entry changes neither memory nor the file (`TestRefusedWriteChangesNothing`); another website open in the same browser cannot post changes to the tool (`TestCrossSiteFormPostIsRefused`); names that look like spreadsheet formulas are neutralised in the CSV.

## Who it's for

Private schools, junior colleges, coaching centres and TVET providers in India and the Philippines that run an annual admission with more applicants than seats, and that today do it on paper, in WhatsApp chats and in a spreadsheet.

## The named rules it implements

This tool implements **no statute**. Category set-asides, seat counts, document lists, weights, tie-breakers and response deadlines are the institution's own policy and are entered by the operator. Where a law fixes any of them for you (for example a reserved-seat rule for private schools), you must enter it yourself and check it against the current rules; nothing is pre-filled.

The open-seats-first order and "issued offers stand, no upgrades" are **this tool's allotment convention**, stated in the interface beside the round. Check them against your own admission policy.

Laws that apply to the data it holds, named only so you know they exist. The tool does not make you compliant with either:

| Law | What it is | Source (looked up 28 December 2026) |
| --- | --- | --- |
| Digital Personal Data Protection Act, 2023 (Act No. 22 of 2023), India | Governs processing of digital personal data | India Code: <https://www.indiacode.nic.in/bitstream/123456789/22037/2/a2023-22.pdf> |
| Data Privacy Act of 2012 (Republic Act No. 10173), Philippines | Governs processing of personal information | National Privacy Commission: <https://www.privacy.gov.ph/data-privacy-act/> |

## Install and run

One binary, nothing outside the Go standard library. Go 1.25 or later.

```sh
go build -o admission-intake-document-checklist .
./admission-intake-document-checklist                       # http://127.0.0.1:8080
./admission-intake-document-checklist -addr 127.0.0.1:8080 -data ./admission-intake-document-checklist-data.json
```

Tests:

```sh
gofmt -l . && go vet ./... && go test ./...
```

Use one data file per intake. Back it up: it is the whole record.

### Where the data is, and who can read it

Everything is in the one JSON file named by `-data`, written with permissions `0600` (readable and writable only by the account that runs the tool), atomically (temporary file, flush, rename). It holds applicants' names, dates of birth, guardian names, phone numbers, email addresses, categories and marks, often of minors. Anyone who can log into that account, read its backups, or get a copy of the file can read all of it. The tool makes no outbound network connection and stores no scanned documents. The CSV download is named `admissions-register.csv`, with no applicant identifier in the name.

## Scope and accuracy (what it does NOT do)

- **No upgrades.** An applicant who holds an offer is never moved to a higher preference in a later round; later rounds fill only seats freed by a decline, a lapse or a withdrawal.
- **No minimum score or per-programme eligibility** (for example a cut-off percentage for Science). Every complete applicant competes for every programme they list.
- **One merit formula per intake**, not one per programme; no per-programme document requirements.
- **No automatic lapse.** An offer past its respond-by date is flagged; the operator records it as lapsed.
- **No messages are sent.** Letters are printed or saved by you; nothing goes by SMS, WhatsApp or email.
- **No scans or uploads.** The checklist records that a document was seen and checked.
- **Duplicate detection is heuristic**: the same name (case, spacing, punctuation and word order ignored) or the same birth date and phone. "A. Rao" and "Asha Rao" are *not* matched.
- **No reinstatement** of a withdrawn application; take it in again (the duplicate check will flag the pair, which you then confirm).
- The register CSV and the letters are this tool's own working layout, not any prescribed form. Read each letter before signing it.
- Not tamper-evident: the log is append-only through the tool, but the JSON file itself can be edited by anyone with access to it.

## Licence

MIT. See `LICENSE`.

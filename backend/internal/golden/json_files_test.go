package golden_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The golden files, as of M9 (plan M9 T16 criterion 3). baseGoldens are the
// files the commit 8a97218 (M8) has, with their SHA-256, except the ones that
// M9 changes on purpose (changedGoldens): a -update run never rewrites one of
// them unnoticed. newGoldens are the files M9 adds. A new file in testdata/
// is listed here, or TestGoldenFilesListed fails.

// changedGoldens: the vet's and the manager's Acasă gain their Introdus azi
// groups (`today`), and the Jurnal rows of entries the routes don't serve
// lose their `correct` and `delete` actions (M9 T13): nothing else changes.
var changedGoldens = []string{
	"farms/section_summary_h5.json",
	"farms/summary_telita.json",
	"home/home_manager.json",
	"home/home_manager_1040.json",
	"home/home_vet.json",
}

var newGoldens = []string{
	"entries/entry_weighing_h51f.json",
	"entries/today_manager.json",
	"entries/today_owner_empty.json",
	"entries/today_vet.json",
	"forms/weighing_hirbovat_h51_vet.json",
	"forms/weighing_telita_h1_20260224_owner.json",
	"history/audit_manager_default.json",
	"history/audit_owner_default.json",
	"history/audit_owner_entry.json",
	"periodtable/table_report_production_cycle_week.json",
	"periodtable/table_report_production_weeks4.json",
	"reports/production_hirbovat_owner.json",
	"reports/production_hirbovat_seria2025.json",
	"reports/production_hirbovat_viewer.json",
	"reports/production_telita_manager_nolaying.json",
}

// priceFree are the changed and new files a viewer or a vet gets (D89,
// D200): they carry no price key.
var priceFree = []string{
	"entries/today_vet.json",
	"forms/weighing_hirbovat_h51_vet.json",
	"home/home_nofarm.json",
	"home/home_vet.json",
	"home/home_vet_telita.json",
	"home/home_viewer.json",
	"reports/production_hirbovat_viewer.json",
}

// m9NullableKeys are the keys the M9 files write as null on purpose, on top
// of the M8 ones: a pointer scalar or object (a stat or cell without a
// figure, a row without a lamp, section or "modified at", a form without an
// existing weighing, an Istoric page without a banner or next cursor, a
// filter that is not set). Any other null is a list the encoder should have
// written as [] (§7.0a).
var m9NullableKeys = append([]string{
	"F", "M", "banner", "cycleId", "diff", "existing", "farmId", "guideF", "lamp", "modifiedAt", "next",
	"sampleSize", "sectionId", "sexHint", "sub", "voiceTranscript",
}, m8NullableKeys...)

// m8NullableKeys are the keys the M8 files write as null on purpose, on top
// of the M7 ones: an open cycle's endDate, a chart point or readout value
// without a figure, a section without a weight, and an entry without a time
// or author. Any other null is a list the encoder should have written as [].
var m8NullableKeys = append([]string{"at", "author", "endDate", "value", "weight"}, m7NullableKeys...)

// baseGoldens is every file of 8a97218 but the changed ones, with its SHA-256.
var baseGoldens = map[string]string{
	"entries/correction_preview_17.json":                       "b77977adc16231f7cd278bfa13eff0113552cc7a31d81b19439cab325f90978b",
	"entries/cycle_new_dryrun_hirbovat.json":                   "dc6e1dadf7b52c86c78d63db0580bc55b008719b7b6456f3765a48f978ed1c36",
	"entries/entry_daily_17_owner.json":                        "f93214e3a187389a45df8e965fc5416e57e73df3395a226418962751560aed88",
	"entries/entry_read_sale_1811.json":                        "143ee13bfa5e85dcfb917b20cf7718218cf14144e45bface0d19b4f89feb7b3d",
	"entries/form_sale_hirbovat.json":                          "b1de04ca27977079c250a325787c67d300cfaa6772ddaba98e9e8b8b0e4d9e9a",
	"entries/form_sale_hirbovat_replay.json":                   "1b2aada2ad44e4bd212798f6bdeb6c90df8cabe36ed8505de6e0228eb4a6ab79",
	"entries/form_transfer_manager.json":                       "e5fe949e2909b908fd508feb43849556b5be9760bdb582e035f0cbfcd595faf2",
	"entries/form_transfer_owner.json":                         "e5fe949e2909b908fd508feb43849556b5be9760bdb582e035f0cbfcd595faf2",
	"entries/sale_confirm_required.json":                       "6b25504c7514eb0e0afbb3e49bd8666bbc51c0eaece11e69fe4f0f3ba5973fe1",
	"entries/sale_dryrun_partial_replay.json":                  "b4ff66b8db203ecdbbe19734c16fbbb2d07ea53f54e0662e7cf1d13e35583e67",
	"entries/transfer_dryrun_ciclu_nou.json":                   "a3d3d9a994ba33ee14608a647ca6004915656bd34e4c251a87abc3ae2d639e3f",
	"farms/bootstrap_owner.json":                               "9f8021702ee09b9558aa61d670d450ae72141ef01d3e0549e0e61d7bf1186181",
	"farms/journal_hirbovat_owner.json":                        "a3004ec173c4868677c99a23fa13a66680e6f42ab2a7466623f85ce0ab907674",
	"farms/journal_hirbovat_types_viewer.json":                 "ecb6ac035a1372dbc759b90cfd76ebcc5d614339d1104d1e7c5de4f807fbf97b",
	"farms/page_hirbovat.json":                                 "3cf4baa354efaf173a2ef7f12f9875963dc28f020c664351a53c23f164f31084",
	"farms/page_telita_empty.json":                             "0ea9312163a31c945afee910df0a84086599953b8909a1c66a8adb7bd107193d",
	"farms/section_page_h5.json":                               "16b3925634bbd2ac3beab185ec69fd23cb9f9dea127635df9c650e9b3aa780f2",
	"farms/section_page_h51.json":                              "16de003e19e9970ca3e2239a8e6d7771f29f03ca8aa43ee11798f994ed2f5520",
	"farms/section_page_h7.json":                               "0b3afefda1abd2bbe423bb5980e131aabd02ae5fb55596029a0ffbd4c5594896",
	"farms/summary_hirbovat.json":                              "65353ee8f74bdfdf3eefc4e5544587f046dcb3ec2c5440d219d4517f8b143c53",
	"farms/summary_hirbovat_seria2025.json":                    "2290cee584e7fb9e469a3503a00e056df09599d17815aa3d76d0dbdc59d58a12",
	"forms/daily_hirbovat_17_vet.json":                         "b569fa16f5189898ea4a51111cb8858ee280fea752335e28ff3a4ecd8b380ae9",
	"forms/daily_hirbovat_18_manager.json":                     "a284dd6d11276c283b2e7386036f88a252e6a82a6b2afffb9872781fc82ccd33",
	"forms/daily_telita.json":                                  "cfef35c7f10f10719febbefcb27bc7285f9fd92442d799153a1bc51bb0f408c6",
	"forms/delivery_hirbovat.json":                             "d3b5146a23b2593610fe30e5c756c81fa2458a946d5c4d6cb1c6bc140dde61b6",
	"forms/feed_daily_hirbovat_18.json":                        "194fdf504ec2f60a407a9ef64b89385d4605134834fbe415c6d08c59e5854593",
	"home/home_manager_telita.json":                            "79a6860e88f98eae24ef7089ff037ad21bcc0b734530dcb9785b723ffe1636fb",
	"home/home_nofarm.json":                                    "8b05e1ac38daff02b88fa0f15d2dc21c01c94a2000e34d21570eea3db353d448",
	"home/home_owner.json":                                     "d933e3a2e1f90fa734132818317053796911c1ca0036018227ded77bf8fe2e13",
	"home/home_vet_telita.json":                                "02e8983b944311235cbe6d0561261e01bcbc7533d4f8569b325a7f00d960a254",
	"home/home_viewer.json":                                    "e705ade6e9cb20b446159098865d41a7bca8ce997e5054d59f2945157adde87c",
	"periodtable/charts_farm_greutate_telita.json":             "5a9b4e101ae3d10571042f69dcfa0894dadc5106abc6cf59d01647e417951236",
	"periodtable/charts_farm_hrana_owner.json":                 "907c41e398ccf59b716d262a3f5f5f2f9fee0ca7562e684cd28f331c7cdab207",
	"periodtable/charts_farm_hrana_viewer.json":                "59ce8cd9638a31ef22ae001b02f83c3bc72f7c4c6d1dbecd5a5109d863aabdbd",
	"periodtable/charts_farm_pasari.json":                      "08d304bd9b008b4c0fe6a0a18e05fac074891435f72d483f554b6ce78a1d3e4f",
	"periodtable/charts_farm_productie.json":                   "6a79eba61eee11fdf1df518b756db5925e673014f740ea4762234516a7755d7b",
	"periodtable/charts_series_pasari.json":                    "a63803ea3de35cdad02cbb77c091dd68cfd04bedd3d4ec606b017b140030d402",
	"periodtable/table_farm_greutate_cycle.json":               "712c7e90e21f5527964836f7715c05c2a0205b6da1f7b0ef95698124df54d537",
	"periodtable/table_farm_greutate_telita.json":              "fd1c4782f1ec9da8136f81ca3664d245c5786b42619a8c2b9f19ae2d189a4e02",
	"periodtable/table_farm_hrana_cycle_owner.json":            "b088ca2474269b98a9fa1db7834efd608d7b61dfcecc0617f0e0b3f6f2797648",
	"periodtable/table_farm_hrana_cycle_viewer.json":           "2b3abe37b7d471874dbadf6af4a1447044526498a8f5b96a3fc729aa37b9ec5c",
	"periodtable/table_farm_pasari_cycle.json":                 "41d99629ecc30e87ff670a881744760f78c15d68847faf35d583428bc4dfddea",
	"periodtable/table_farm_pasari_halls.json":                 "fe3049188830f75cd76e60bace37bcbfecf93ec37206c413c7aad250392ad8da",
	"periodtable/table_farm_pasari_sections_grain_week.json":   "d0cf44a1e1867a164ec5d03dc401470e94695c25bc512a978aa3b15b6412e4e7",
	"periodtable/table_farm_productie_cycle.json":              "c8af44f7d45df2d9cc875b93bbe95816289d5bb35b85138868130a5dc8a36533",
	"periodtable/table_farm_productie_sections.json":           "1ad03d88d24da62d62720c1662e4476f2cc896e2475c58e3268ecead6509fe79",
	"periodtable/table_farm_rezumat_before24.json":             "37bcd46e743bb572189a947816c0e099d2b82343379a122c9e3ac3c70484060b",
	"periodtable/table_farm_rezumat_before56.json":             "2dd6a83f2c10e2fb277fb08bec294dcadd51faf776a457fc0791e62e3f5e44fe",
	"periodtable/table_farm_rezumat_cycle.json":                "d2296d9d0507f4b0805f0da9e00d2614ad3cf5001132f52e6bbfdbc7c479dae3",
	"periodtable/table_farm_rezumat_grain_week.json":           "6a4dd7d7fb7bff4c2bf9d84ad6062c872d546dffb945f21e4bce5a672ea2806d",
	"periodtable/table_farm_rezumat_seria2025.json":            "8f04b12c84cde656344628ff5976d82fe7cc9919259f52bef3e5b0df51308e0c",
	"periodtable/table_farm_rezumat_telita_growth.json":        "026d38fe7920e5c36e75ebdd21e00391ceeeb1600f8662258df364629afbcd78",
	"periodtable/table_farm_rezumat_weeks4.json":               "8ca90b96baa199c643f9aec828a464e0eec85669554e18f01d3bcef997e03f0b",
	"periodtable/table_report_feed_before56.json":              "f0bee25a5b2399676a26c157a66441a174759b2765c92e4c5d4e5dde6a2e10a2",
	"periodtable/table_report_feed_cycle.json":                 "fba569142b1aaec31ebdfddb6739afac3a7f5f9bac33562535c1db75449b9f5d",
	"periodtable/table_section_h51_productie.json":             "73ab7d8b710814d5400e50ceebb625d84b89b9724f897b05342fa9ec2698acf3",
	"periodtable/table_section_h5_pasari_weeks8.json":          "5a8c05030d2dd2d2826a74b3bb4f8b9fc369278afcc970c5fb8295a9a1ef83a5",
	"periodtable/table_section_h7_pasari.json":                 "1f258a89b34f4856eef07e3e833293ba1aaba250199d420627ae362eb3624df2",
	"periodtable/table_series_seria2025_pasari.json":           "54d7d9b7805e89040475aa4d98eb3588f347cd258b5e42e64402f91e20466c18",
	"periodtable/table_series_seria2026_pasari.json":           "46a333f1c687f1b67d63f8e4cf87a18868b366a04d18ff7ace986acde75dfd63",
	"periodtable/table_series_seria2026_pasari_fromsapt1.json": "8c3340eafc9ee35f8e84105059215118ce46d4ed719fa3d97c85059327f4287e",
	"prices/unpriced_owner.json":                               "b3050e12b1217d8850f4f7c6b0824f043a1a8c29ea927a71dbc1bba81fe97031",
	"reports/feed_manager.json":                                "1871a77a0b448d9dcc1e2d1a2f1f1693a8262f23b03b98a8884ee7220bce18a0",
	"reports/feed_owner.json":                                  "3592059b0f63c5840886a5c91537e9fd066e6983e547072ddddf84152b3895ca",
	"reports/feed_owner_deliveries_page2.json":                 "890ce6916a2a9d825d6e47fa56c82efa5f9b8b4c780af7f907e400a8bee7377e",
	"reports/feed_telita_interval.json":                        "93f08d339a87af412787aa1f05449009628edb1b34f7a6a78df4da6ca5281d1f",
	"reports/feed_viewer.json":                                 "85ae38667f697b752a262e4102b65475975365b8da6259888fdfcdee3c891b6d",
	"series/page_seria2025_owner.json":                         "9b90ef41e957113cac577473c7f92d421f181146a995ef115521e162033b5271",
	"series/page_seria2026_owner.json":                         "80778a8c358b03afae88adea7df8c8a09116b3f10937750f95359dbbe1767311",
	"series/page_seria2026_viewer_hirbovat.json":               "56d3e3d8761eca7ee610c527387ffc7659282e56048936de702322a045807e16",
}

func readGolden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestBaseGoldenFilesUnchanged fails when a file of the M8 base differs from
// its base bytes.
func TestBaseGoldenFilesUnchanged(t *testing.T) {
	for name, want := range baseGoldens {
		t.Run(name, func(t *testing.T) {
			sum := sha256.Sum256(readGolden(t, name))
			if got := hex.EncodeToString(sum[:]); got != want {
				t.Errorf("%s changed: sha256 %s, want the base %s", name, got, want)
			}
		})
	}
}

// TestGoldenFilesListed fails for a golden file that is neither a base, a
// changed nor a new file, and for a listed file that is missing.
func TestGoldenFilesListed(t *testing.T) {
	err := filepath.WalkDir("testdata", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(path), "testdata/")
		_, base := baseGoldens[name]
		if !base && !slices.Contains(changedGoldens, name) && !slices.Contains(newGoldens, name) {
			t.Errorf("%s is neither a base, a changed nor an M9 golden file", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	listed := slices.Concat(slices.Collect(maps.Keys(baseGoldens)), changedGoldens, newGoldens)
	for _, name := range listed {
		if _, err := os.Stat(filepath.Join("testdata", name)); err != nil {
			t.Errorf("golden file %s: %v", name, err)
		}
	}
}

// TestChangedAndNewGoldenFiles walks each changed and new file for null lists
// (§7.0a) and the viewer, vet and no-farm files for price keys (D89, D200).
func TestChangedAndNewGoldenFiles(t *testing.T) {
	for _, name := range slices.Concat(changedGoldens, newGoldens) {
		t.Run(name, func(t *testing.T) {
			b := readGolden(t, name)
			var v any
			if err := json.Unmarshal(b, &v); err != nil {
				t.Fatal(err)
			}
			// A table cell without a figure is null (§7.4): its key is the
			// cell id ("egg.total"), so a null under `cells` is allowed.
			p := slices.DeleteFunc(nullLists(v, m9NullableKeys), func(path string) bool { return strings.Contains(path, ".cells.") })
			if len(p) > 0 {
				t.Errorf("null lists at %q", p)
			}
			if !slices.Contains(priceFree, name) {
				return
			}
			found, err := priceFields(b)
			if err != nil {
				t.Fatal(err)
			}
			if len(found) > 0 {
				t.Errorf("price keys at %q", found)
			}
		})
	}
}

// Results of every mix of string, float64, float32, int, bool, error and int8,
// two and three at a time, and four with a float and an error last. Each
// function returns its zero values (the error non-nil) or other values, once
// as constants and once after a call, so constants, registers and memory
// results all meet. A dev build stored a float constant result through the
// register that held the result pointer (tier0 x86-64, results in memory).
// Written by a script; the shapes are all combinations, none hand picked.
package main

import (
	"errors"
	"fmt"
)

var errX = errors.New("x")

//go:noinline
func src(fail bool) (float64, error) {
	if fail {
		return 0, errX
	}
	return 1.5, nil
}

func try(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "PANIC", r)
		}
	}()
	fn()
}

func r_ss(fail bool) (string, string) {
	if fail {
		return "", ""
	}
	return "s", "s"
}

func r_ssc(fail bool) (string, string) {
	if _, err := src(fail); err != nil {
		return "", ""
	}
	return "s", "s"
}

func r_sf(fail bool) (string, float64) {
	if fail {
		return "", 0
	}
	return "s", 1.5
}

func r_sfc(fail bool) (string, float64) {
	if _, err := src(fail); err != nil {
		return "", 0
	}
	return "s", 1.5
}

func r_sg(fail bool) (string, float32) {
	if fail {
		return "", 0
	}
	return "s", 2.5
}

func r_sgc(fail bool) (string, float32) {
	if _, err := src(fail); err != nil {
		return "", 0
	}
	return "s", 2.5
}

func r_si(fail bool) (string, int) {
	if fail {
		return "", 0
	}
	return "s", 3
}

func r_sic(fail bool) (string, int) {
	if _, err := src(fail); err != nil {
		return "", 0
	}
	return "s", 3
}

func r_sb(fail bool) (string, bool) {
	if fail {
		return "", false
	}
	return "s", true
}

func r_sbc(fail bool) (string, bool) {
	if _, err := src(fail); err != nil {
		return "", false
	}
	return "s", true
}

func r_se(fail bool) (string, error) {
	if fail {
		return "", errX
	}
	return "s", nil
}

func r_sec(fail bool) (string, error) {
	if _, err := src(fail); err != nil {
		return "", errX
	}
	return "s", nil
}

func r_sh(fail bool) (string, int8) {
	if fail {
		return "", 0
	}
	return "s", -4
}

func r_shc(fail bool) (string, int8) {
	if _, err := src(fail); err != nil {
		return "", 0
	}
	return "s", -4
}

func r_fs(fail bool) (float64, string) {
	if fail {
		return 0, ""
	}
	return 1.5, "s"
}

func r_fsc(fail bool) (float64, string) {
	if _, err := src(fail); err != nil {
		return 0, ""
	}
	return 1.5, "s"
}

func r_ff(fail bool) (float64, float64) {
	if fail {
		return 0, 0
	}
	return 1.5, 1.5
}

func r_ffc(fail bool) (float64, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 1.5, 1.5
}

func r_fg(fail bool) (float64, float32) {
	if fail {
		return 0, 0
	}
	return 1.5, 2.5
}

func r_fgc(fail bool) (float64, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 1.5, 2.5
}

func r_fi(fail bool) (float64, int) {
	if fail {
		return 0, 0
	}
	return 1.5, 3
}

func r_fic(fail bool) (float64, int) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 1.5, 3
}

func r_fb(fail bool) (float64, bool) {
	if fail {
		return 0, false
	}
	return 1.5, true
}

func r_fbc(fail bool) (float64, bool) {
	if _, err := src(fail); err != nil {
		return 0, false
	}
	return 1.5, true
}

func r_fe(fail bool) (float64, error) {
	if fail {
		return 0, errX
	}
	return 1.5, nil
}

func r_fec(fail bool) (float64, error) {
	if _, err := src(fail); err != nil {
		return 0, errX
	}
	return 1.5, nil
}

func r_fh(fail bool) (float64, int8) {
	if fail {
		return 0, 0
	}
	return 1.5, -4
}

func r_fhc(fail bool) (float64, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 1.5, -4
}

func r_gs(fail bool) (float32, string) {
	if fail {
		return 0, ""
	}
	return 2.5, "s"
}

func r_gsc(fail bool) (float32, string) {
	if _, err := src(fail); err != nil {
		return 0, ""
	}
	return 2.5, "s"
}

func r_gf(fail bool) (float32, float64) {
	if fail {
		return 0, 0
	}
	return 2.5, 1.5
}

func r_gfc(fail bool) (float32, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 2.5, 1.5
}

func r_gg(fail bool) (float32, float32) {
	if fail {
		return 0, 0
	}
	return 2.5, 2.5
}

func r_ggc(fail bool) (float32, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 2.5, 2.5
}

func r_gi(fail bool) (float32, int) {
	if fail {
		return 0, 0
	}
	return 2.5, 3
}

func r_gic(fail bool) (float32, int) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 2.5, 3
}

func r_gb(fail bool) (float32, bool) {
	if fail {
		return 0, false
	}
	return 2.5, true
}

func r_gbc(fail bool) (float32, bool) {
	if _, err := src(fail); err != nil {
		return 0, false
	}
	return 2.5, true
}

func r_ge(fail bool) (float32, error) {
	if fail {
		return 0, errX
	}
	return 2.5, nil
}

func r_gec(fail bool) (float32, error) {
	if _, err := src(fail); err != nil {
		return 0, errX
	}
	return 2.5, nil
}

func r_gh(fail bool) (float32, int8) {
	if fail {
		return 0, 0
	}
	return 2.5, -4
}

func r_ghc(fail bool) (float32, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 2.5, -4
}

func r_is(fail bool) (int, string) {
	if fail {
		return 0, ""
	}
	return 3, "s"
}

func r_isc(fail bool) (int, string) {
	if _, err := src(fail); err != nil {
		return 0, ""
	}
	return 3, "s"
}

func r_if(fail bool) (int, float64) {
	if fail {
		return 0, 0
	}
	return 3, 1.5
}

func r_ifc(fail bool) (int, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 3, 1.5
}

func r_ig(fail bool) (int, float32) {
	if fail {
		return 0, 0
	}
	return 3, 2.5
}

func r_igc(fail bool) (int, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 3, 2.5
}

func r_ii(fail bool) (int, int) {
	if fail {
		return 0, 0
	}
	return 3, 3
}

func r_iic(fail bool) (int, int) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 3, 3
}

func r_ib(fail bool) (int, bool) {
	if fail {
		return 0, false
	}
	return 3, true
}

func r_ibc(fail bool) (int, bool) {
	if _, err := src(fail); err != nil {
		return 0, false
	}
	return 3, true
}

func r_ie(fail bool) (int, error) {
	if fail {
		return 0, errX
	}
	return 3, nil
}

func r_iec(fail bool) (int, error) {
	if _, err := src(fail); err != nil {
		return 0, errX
	}
	return 3, nil
}

func r_ih(fail bool) (int, int8) {
	if fail {
		return 0, 0
	}
	return 3, -4
}

func r_ihc(fail bool) (int, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return 3, -4
}

func r_bs(fail bool) (bool, string) {
	if fail {
		return false, ""
	}
	return true, "s"
}

func r_bsc(fail bool) (bool, string) {
	if _, err := src(fail); err != nil {
		return false, ""
	}
	return true, "s"
}

func r_bf(fail bool) (bool, float64) {
	if fail {
		return false, 0
	}
	return true, 1.5
}

func r_bfc(fail bool) (bool, float64) {
	if _, err := src(fail); err != nil {
		return false, 0
	}
	return true, 1.5
}

func r_bg(fail bool) (bool, float32) {
	if fail {
		return false, 0
	}
	return true, 2.5
}

func r_bgc(fail bool) (bool, float32) {
	if _, err := src(fail); err != nil {
		return false, 0
	}
	return true, 2.5
}

func r_bi(fail bool) (bool, int) {
	if fail {
		return false, 0
	}
	return true, 3
}

func r_bic(fail bool) (bool, int) {
	if _, err := src(fail); err != nil {
		return false, 0
	}
	return true, 3
}

func r_bb(fail bool) (bool, bool) {
	if fail {
		return false, false
	}
	return true, true
}

func r_bbc(fail bool) (bool, bool) {
	if _, err := src(fail); err != nil {
		return false, false
	}
	return true, true
}

func r_be(fail bool) (bool, error) {
	if fail {
		return false, errX
	}
	return true, nil
}

func r_bec(fail bool) (bool, error) {
	if _, err := src(fail); err != nil {
		return false, errX
	}
	return true, nil
}

func r_bh(fail bool) (bool, int8) {
	if fail {
		return false, 0
	}
	return true, -4
}

func r_bhc(fail bool) (bool, int8) {
	if _, err := src(fail); err != nil {
		return false, 0
	}
	return true, -4
}

func r_es(fail bool) (error, string) {
	if fail {
		return errX, ""
	}
	return nil, "s"
}

func r_esc(fail bool) (error, string) {
	if _, err := src(fail); err != nil {
		return errX, ""
	}
	return nil, "s"
}

func r_ef(fail bool) (error, float64) {
	if fail {
		return errX, 0
	}
	return nil, 1.5
}

func r_efc(fail bool) (error, float64) {
	if _, err := src(fail); err != nil {
		return errX, 0
	}
	return nil, 1.5
}

func r_eg(fail bool) (error, float32) {
	if fail {
		return errX, 0
	}
	return nil, 2.5
}

func r_egc(fail bool) (error, float32) {
	if _, err := src(fail); err != nil {
		return errX, 0
	}
	return nil, 2.5
}

func r_ei(fail bool) (error, int) {
	if fail {
		return errX, 0
	}
	return nil, 3
}

func r_eic(fail bool) (error, int) {
	if _, err := src(fail); err != nil {
		return errX, 0
	}
	return nil, 3
}

func r_eb(fail bool) (error, bool) {
	if fail {
		return errX, false
	}
	return nil, true
}

func r_ebc(fail bool) (error, bool) {
	if _, err := src(fail); err != nil {
		return errX, false
	}
	return nil, true
}

func r_ee(fail bool) (error, error) {
	if fail {
		return errX, errX
	}
	return nil, nil
}

func r_eec(fail bool) (error, error) {
	if _, err := src(fail); err != nil {
		return errX, errX
	}
	return nil, nil
}

func r_eh(fail bool) (error, int8) {
	if fail {
		return errX, 0
	}
	return nil, -4
}

func r_ehc(fail bool) (error, int8) {
	if _, err := src(fail); err != nil {
		return errX, 0
	}
	return nil, -4
}

func r_hs(fail bool) (int8, string) {
	if fail {
		return 0, ""
	}
	return -4, "s"
}

func r_hsc(fail bool) (int8, string) {
	if _, err := src(fail); err != nil {
		return 0, ""
	}
	return -4, "s"
}

func r_hf(fail bool) (int8, float64) {
	if fail {
		return 0, 0
	}
	return -4, 1.5
}

func r_hfc(fail bool) (int8, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return -4, 1.5
}

func r_hg(fail bool) (int8, float32) {
	if fail {
		return 0, 0
	}
	return -4, 2.5
}

func r_hgc(fail bool) (int8, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return -4, 2.5
}

func r_hi(fail bool) (int8, int) {
	if fail {
		return 0, 0
	}
	return -4, 3
}

func r_hic(fail bool) (int8, int) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return -4, 3
}

func r_hb(fail bool) (int8, bool) {
	if fail {
		return 0, false
	}
	return -4, true
}

func r_hbc(fail bool) (int8, bool) {
	if _, err := src(fail); err != nil {
		return 0, false
	}
	return -4, true
}

func r_he(fail bool) (int8, error) {
	if fail {
		return 0, errX
	}
	return -4, nil
}

func r_hec(fail bool) (int8, error) {
	if _, err := src(fail); err != nil {
		return 0, errX
	}
	return -4, nil
}

func r_hh(fail bool) (int8, int8) {
	if fail {
		return 0, 0
	}
	return -4, -4
}

func r_hhc(fail bool) (int8, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0
	}
	return -4, -4
}

func r_sss(fail bool) (string, string, string) {
	if fail {
		return "", "", ""
	}
	return "s", "s", "s"
}

func r_sssc(fail bool) (string, string, string) {
	if _, err := src(fail); err != nil {
		return "", "", ""
	}
	return "s", "s", "s"
}

func r_ssf(fail bool) (string, string, float64) {
	if fail {
		return "", "", 0
	}
	return "s", "s", 1.5
}

func r_ssfc(fail bool) (string, string, float64) {
	if _, err := src(fail); err != nil {
		return "", "", 0
	}
	return "s", "s", 1.5
}

func r_ssg(fail bool) (string, string, float32) {
	if fail {
		return "", "", 0
	}
	return "s", "s", 2.5
}

func r_ssgc(fail bool) (string, string, float32) {
	if _, err := src(fail); err != nil {
		return "", "", 0
	}
	return "s", "s", 2.5
}

func r_ssi(fail bool) (string, string, int) {
	if fail {
		return "", "", 0
	}
	return "s", "s", 3
}

func r_ssic(fail bool) (string, string, int) {
	if _, err := src(fail); err != nil {
		return "", "", 0
	}
	return "s", "s", 3
}

func r_ssb(fail bool) (string, string, bool) {
	if fail {
		return "", "", false
	}
	return "s", "s", true
}

func r_ssbc(fail bool) (string, string, bool) {
	if _, err := src(fail); err != nil {
		return "", "", false
	}
	return "s", "s", true
}

func r_sse(fail bool) (string, string, error) {
	if fail {
		return "", "", errX
	}
	return "s", "s", nil
}

func r_ssec(fail bool) (string, string, error) {
	if _, err := src(fail); err != nil {
		return "", "", errX
	}
	return "s", "s", nil
}

func r_ssh(fail bool) (string, string, int8) {
	if fail {
		return "", "", 0
	}
	return "s", "s", -4
}

func r_sshc(fail bool) (string, string, int8) {
	if _, err := src(fail); err != nil {
		return "", "", 0
	}
	return "s", "s", -4
}

func r_sfs(fail bool) (string, float64, string) {
	if fail {
		return "", 0, ""
	}
	return "s", 1.5, "s"
}

func r_sfsc(fail bool) (string, float64, string) {
	if _, err := src(fail); err != nil {
		return "", 0, ""
	}
	return "s", 1.5, "s"
}

func r_sff(fail bool) (string, float64, float64) {
	if fail {
		return "", 0, 0
	}
	return "s", 1.5, 1.5
}

func r_sffc(fail bool) (string, float64, float64) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 1.5, 1.5
}

func r_sfg(fail bool) (string, float64, float32) {
	if fail {
		return "", 0, 0
	}
	return "s", 1.5, 2.5
}

func r_sfgc(fail bool) (string, float64, float32) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 1.5, 2.5
}

func r_sfi(fail bool) (string, float64, int) {
	if fail {
		return "", 0, 0
	}
	return "s", 1.5, 3
}

func r_sfic(fail bool) (string, float64, int) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 1.5, 3
}

func r_sfb(fail bool) (string, float64, bool) {
	if fail {
		return "", 0, false
	}
	return "s", 1.5, true
}

func r_sfbc(fail bool) (string, float64, bool) {
	if _, err := src(fail); err != nil {
		return "", 0, false
	}
	return "s", 1.5, true
}

func r_sfe(fail bool) (string, float64, error) {
	if fail {
		return "", 0, errX
	}
	return "s", 1.5, nil
}

func r_sfec(fail bool) (string, float64, error) {
	if _, err := src(fail); err != nil {
		return "", 0, errX
	}
	return "s", 1.5, nil
}

func r_sfh(fail bool) (string, float64, int8) {
	if fail {
		return "", 0, 0
	}
	return "s", 1.5, -4
}

func r_sfhc(fail bool) (string, float64, int8) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 1.5, -4
}

func r_sgs(fail bool) (string, float32, string) {
	if fail {
		return "", 0, ""
	}
	return "s", 2.5, "s"
}

func r_sgsc(fail bool) (string, float32, string) {
	if _, err := src(fail); err != nil {
		return "", 0, ""
	}
	return "s", 2.5, "s"
}

func r_sgf(fail bool) (string, float32, float64) {
	if fail {
		return "", 0, 0
	}
	return "s", 2.5, 1.5
}

func r_sgfc(fail bool) (string, float32, float64) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 2.5, 1.5
}

func r_sgg(fail bool) (string, float32, float32) {
	if fail {
		return "", 0, 0
	}
	return "s", 2.5, 2.5
}

func r_sggc(fail bool) (string, float32, float32) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 2.5, 2.5
}

func r_sgi(fail bool) (string, float32, int) {
	if fail {
		return "", 0, 0
	}
	return "s", 2.5, 3
}

func r_sgic(fail bool) (string, float32, int) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 2.5, 3
}

func r_sgb(fail bool) (string, float32, bool) {
	if fail {
		return "", 0, false
	}
	return "s", 2.5, true
}

func r_sgbc(fail bool) (string, float32, bool) {
	if _, err := src(fail); err != nil {
		return "", 0, false
	}
	return "s", 2.5, true
}

func r_sge(fail bool) (string, float32, error) {
	if fail {
		return "", 0, errX
	}
	return "s", 2.5, nil
}

func r_sgec(fail bool) (string, float32, error) {
	if _, err := src(fail); err != nil {
		return "", 0, errX
	}
	return "s", 2.5, nil
}

func r_sgh(fail bool) (string, float32, int8) {
	if fail {
		return "", 0, 0
	}
	return "s", 2.5, -4
}

func r_sghc(fail bool) (string, float32, int8) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 2.5, -4
}

func r_sis(fail bool) (string, int, string) {
	if fail {
		return "", 0, ""
	}
	return "s", 3, "s"
}

func r_sisc(fail bool) (string, int, string) {
	if _, err := src(fail); err != nil {
		return "", 0, ""
	}
	return "s", 3, "s"
}

func r_sif(fail bool) (string, int, float64) {
	if fail {
		return "", 0, 0
	}
	return "s", 3, 1.5
}

func r_sifc(fail bool) (string, int, float64) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 3, 1.5
}

func r_sig(fail bool) (string, int, float32) {
	if fail {
		return "", 0, 0
	}
	return "s", 3, 2.5
}

func r_sigc(fail bool) (string, int, float32) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 3, 2.5
}

func r_sii(fail bool) (string, int, int) {
	if fail {
		return "", 0, 0
	}
	return "s", 3, 3
}

func r_siic(fail bool) (string, int, int) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 3, 3
}

func r_sib(fail bool) (string, int, bool) {
	if fail {
		return "", 0, false
	}
	return "s", 3, true
}

func r_sibc(fail bool) (string, int, bool) {
	if _, err := src(fail); err != nil {
		return "", 0, false
	}
	return "s", 3, true
}

func r_sie(fail bool) (string, int, error) {
	if fail {
		return "", 0, errX
	}
	return "s", 3, nil
}

func r_siec(fail bool) (string, int, error) {
	if _, err := src(fail); err != nil {
		return "", 0, errX
	}
	return "s", 3, nil
}

func r_sih(fail bool) (string, int, int8) {
	if fail {
		return "", 0, 0
	}
	return "s", 3, -4
}

func r_sihc(fail bool) (string, int, int8) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", 3, -4
}

func r_sbs(fail bool) (string, bool, string) {
	if fail {
		return "", false, ""
	}
	return "s", true, "s"
}

func r_sbsc(fail bool) (string, bool, string) {
	if _, err := src(fail); err != nil {
		return "", false, ""
	}
	return "s", true, "s"
}

func r_sbf(fail bool) (string, bool, float64) {
	if fail {
		return "", false, 0
	}
	return "s", true, 1.5
}

func r_sbfc(fail bool) (string, bool, float64) {
	if _, err := src(fail); err != nil {
		return "", false, 0
	}
	return "s", true, 1.5
}

func r_sbg(fail bool) (string, bool, float32) {
	if fail {
		return "", false, 0
	}
	return "s", true, 2.5
}

func r_sbgc(fail bool) (string, bool, float32) {
	if _, err := src(fail); err != nil {
		return "", false, 0
	}
	return "s", true, 2.5
}

func r_sbi(fail bool) (string, bool, int) {
	if fail {
		return "", false, 0
	}
	return "s", true, 3
}

func r_sbic(fail bool) (string, bool, int) {
	if _, err := src(fail); err != nil {
		return "", false, 0
	}
	return "s", true, 3
}

func r_sbb(fail bool) (string, bool, bool) {
	if fail {
		return "", false, false
	}
	return "s", true, true
}

func r_sbbc(fail bool) (string, bool, bool) {
	if _, err := src(fail); err != nil {
		return "", false, false
	}
	return "s", true, true
}

func r_sbe(fail bool) (string, bool, error) {
	if fail {
		return "", false, errX
	}
	return "s", true, nil
}

func r_sbec(fail bool) (string, bool, error) {
	if _, err := src(fail); err != nil {
		return "", false, errX
	}
	return "s", true, nil
}

func r_sbh(fail bool) (string, bool, int8) {
	if fail {
		return "", false, 0
	}
	return "s", true, -4
}

func r_sbhc(fail bool) (string, bool, int8) {
	if _, err := src(fail); err != nil {
		return "", false, 0
	}
	return "s", true, -4
}

func r_ses(fail bool) (string, error, string) {
	if fail {
		return "", errX, ""
	}
	return "s", nil, "s"
}

func r_sesc(fail bool) (string, error, string) {
	if _, err := src(fail); err != nil {
		return "", errX, ""
	}
	return "s", nil, "s"
}

func r_sef(fail bool) (string, error, float64) {
	if fail {
		return "", errX, 0
	}
	return "s", nil, 1.5
}

func r_sefc(fail bool) (string, error, float64) {
	if _, err := src(fail); err != nil {
		return "", errX, 0
	}
	return "s", nil, 1.5
}

func r_seg(fail bool) (string, error, float32) {
	if fail {
		return "", errX, 0
	}
	return "s", nil, 2.5
}

func r_segc(fail bool) (string, error, float32) {
	if _, err := src(fail); err != nil {
		return "", errX, 0
	}
	return "s", nil, 2.5
}

func r_sei(fail bool) (string, error, int) {
	if fail {
		return "", errX, 0
	}
	return "s", nil, 3
}

func r_seic(fail bool) (string, error, int) {
	if _, err := src(fail); err != nil {
		return "", errX, 0
	}
	return "s", nil, 3
}

func r_seb(fail bool) (string, error, bool) {
	if fail {
		return "", errX, false
	}
	return "s", nil, true
}

func r_sebc(fail bool) (string, error, bool) {
	if _, err := src(fail); err != nil {
		return "", errX, false
	}
	return "s", nil, true
}

func r_see(fail bool) (string, error, error) {
	if fail {
		return "", errX, errX
	}
	return "s", nil, nil
}

func r_seec(fail bool) (string, error, error) {
	if _, err := src(fail); err != nil {
		return "", errX, errX
	}
	return "s", nil, nil
}

func r_seh(fail bool) (string, error, int8) {
	if fail {
		return "", errX, 0
	}
	return "s", nil, -4
}

func r_sehc(fail bool) (string, error, int8) {
	if _, err := src(fail); err != nil {
		return "", errX, 0
	}
	return "s", nil, -4
}

func r_shs(fail bool) (string, int8, string) {
	if fail {
		return "", 0, ""
	}
	return "s", -4, "s"
}

func r_shsc(fail bool) (string, int8, string) {
	if _, err := src(fail); err != nil {
		return "", 0, ""
	}
	return "s", -4, "s"
}

func r_shf(fail bool) (string, int8, float64) {
	if fail {
		return "", 0, 0
	}
	return "s", -4, 1.5
}

func r_shfc(fail bool) (string, int8, float64) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", -4, 1.5
}

func r_shg(fail bool) (string, int8, float32) {
	if fail {
		return "", 0, 0
	}
	return "s", -4, 2.5
}

func r_shgc(fail bool) (string, int8, float32) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", -4, 2.5
}

func r_shi(fail bool) (string, int8, int) {
	if fail {
		return "", 0, 0
	}
	return "s", -4, 3
}

func r_shic(fail bool) (string, int8, int) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", -4, 3
}

func r_shb(fail bool) (string, int8, bool) {
	if fail {
		return "", 0, false
	}
	return "s", -4, true
}

func r_shbc(fail bool) (string, int8, bool) {
	if _, err := src(fail); err != nil {
		return "", 0, false
	}
	return "s", -4, true
}

func r_she(fail bool) (string, int8, error) {
	if fail {
		return "", 0, errX
	}
	return "s", -4, nil
}

func r_shec(fail bool) (string, int8, error) {
	if _, err := src(fail); err != nil {
		return "", 0, errX
	}
	return "s", -4, nil
}

func r_shh(fail bool) (string, int8, int8) {
	if fail {
		return "", 0, 0
	}
	return "s", -4, -4
}

func r_shhc(fail bool) (string, int8, int8) {
	if _, err := src(fail); err != nil {
		return "", 0, 0
	}
	return "s", -4, -4
}

func r_fss(fail bool) (float64, string, string) {
	if fail {
		return 0, "", ""
	}
	return 1.5, "s", "s"
}

func r_fssc(fail bool) (float64, string, string) {
	if _, err := src(fail); err != nil {
		return 0, "", ""
	}
	return 1.5, "s", "s"
}

func r_fsf(fail bool) (float64, string, float64) {
	if fail {
		return 0, "", 0
	}
	return 1.5, "s", 1.5
}

func r_fsfc(fail bool) (float64, string, float64) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 1.5, "s", 1.5
}

func r_fsg(fail bool) (float64, string, float32) {
	if fail {
		return 0, "", 0
	}
	return 1.5, "s", 2.5
}

func r_fsgc(fail bool) (float64, string, float32) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 1.5, "s", 2.5
}

func r_fsi(fail bool) (float64, string, int) {
	if fail {
		return 0, "", 0
	}
	return 1.5, "s", 3
}

func r_fsic(fail bool) (float64, string, int) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 1.5, "s", 3
}

func r_fsb(fail bool) (float64, string, bool) {
	if fail {
		return 0, "", false
	}
	return 1.5, "s", true
}

func r_fsbc(fail bool) (float64, string, bool) {
	if _, err := src(fail); err != nil {
		return 0, "", false
	}
	return 1.5, "s", true
}

func r_fse(fail bool) (float64, string, error) {
	if fail {
		return 0, "", errX
	}
	return 1.5, "s", nil
}

func r_fsec(fail bool) (float64, string, error) {
	if _, err := src(fail); err != nil {
		return 0, "", errX
	}
	return 1.5, "s", nil
}

func r_fsh(fail bool) (float64, string, int8) {
	if fail {
		return 0, "", 0
	}
	return 1.5, "s", -4
}

func r_fshc(fail bool) (float64, string, int8) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 1.5, "s", -4
}

func r_ffs(fail bool) (float64, float64, string) {
	if fail {
		return 0, 0, ""
	}
	return 1.5, 1.5, "s"
}

func r_ffsc(fail bool) (float64, float64, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 1.5, 1.5, "s"
}

func r_fff(fail bool) (float64, float64, float64) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 1.5, 1.5
}

func r_fffc(fail bool) (float64, float64, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 1.5, 1.5
}

func r_ffg(fail bool) (float64, float64, float32) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 1.5, 2.5
}

func r_ffgc(fail bool) (float64, float64, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 1.5, 2.5
}

func r_ffi(fail bool) (float64, float64, int) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 1.5, 3
}

func r_ffic(fail bool) (float64, float64, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 1.5, 3
}

func r_ffb(fail bool) (float64, float64, bool) {
	if fail {
		return 0, 0, false
	}
	return 1.5, 1.5, true
}

func r_ffbc(fail bool) (float64, float64, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 1.5, 1.5, true
}

func r_ffe(fail bool) (float64, float64, error) {
	if fail {
		return 0, 0, errX
	}
	return 1.5, 1.5, nil
}

func r_ffec(fail bool) (float64, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 1.5, 1.5, nil
}

func r_ffh(fail bool) (float64, float64, int8) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 1.5, -4
}

func r_ffhc(fail bool) (float64, float64, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 1.5, -4
}

func r_fgs(fail bool) (float64, float32, string) {
	if fail {
		return 0, 0, ""
	}
	return 1.5, 2.5, "s"
}

func r_fgsc(fail bool) (float64, float32, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 1.5, 2.5, "s"
}

func r_fgf(fail bool) (float64, float32, float64) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 2.5, 1.5
}

func r_fgfc(fail bool) (float64, float32, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 2.5, 1.5
}

func r_fgg(fail bool) (float64, float32, float32) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 2.5, 2.5
}

func r_fggc(fail bool) (float64, float32, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 2.5, 2.5
}

func r_fgi(fail bool) (float64, float32, int) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 2.5, 3
}

func r_fgic(fail bool) (float64, float32, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 2.5, 3
}

func r_fgb(fail bool) (float64, float32, bool) {
	if fail {
		return 0, 0, false
	}
	return 1.5, 2.5, true
}

func r_fgbc(fail bool) (float64, float32, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 1.5, 2.5, true
}

func r_fge(fail bool) (float64, float32, error) {
	if fail {
		return 0, 0, errX
	}
	return 1.5, 2.5, nil
}

func r_fgec(fail bool) (float64, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 1.5, 2.5, nil
}

func r_fgh(fail bool) (float64, float32, int8) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 2.5, -4
}

func r_fghc(fail bool) (float64, float32, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 2.5, -4
}

func r_fis(fail bool) (float64, int, string) {
	if fail {
		return 0, 0, ""
	}
	return 1.5, 3, "s"
}

func r_fisc(fail bool) (float64, int, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 1.5, 3, "s"
}

func r_fif(fail bool) (float64, int, float64) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 3, 1.5
}

func r_fifc(fail bool) (float64, int, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 3, 1.5
}

func r_fig(fail bool) (float64, int, float32) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 3, 2.5
}

func r_figc(fail bool) (float64, int, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 3, 2.5
}

func r_fii(fail bool) (float64, int, int) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 3, 3
}

func r_fiic(fail bool) (float64, int, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 3, 3
}

func r_fib(fail bool) (float64, int, bool) {
	if fail {
		return 0, 0, false
	}
	return 1.5, 3, true
}

func r_fibc(fail bool) (float64, int, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 1.5, 3, true
}

func r_fie(fail bool) (float64, int, error) {
	if fail {
		return 0, 0, errX
	}
	return 1.5, 3, nil
}

func r_fiec(fail bool) (float64, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 1.5, 3, nil
}

func r_fih(fail bool) (float64, int, int8) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, 3, -4
}

func r_fihc(fail bool) (float64, int, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, 3, -4
}

func r_fbs(fail bool) (float64, bool, string) {
	if fail {
		return 0, false, ""
	}
	return 1.5, true, "s"
}

func r_fbsc(fail bool) (float64, bool, string) {
	if _, err := src(fail); err != nil {
		return 0, false, ""
	}
	return 1.5, true, "s"
}

func r_fbf(fail bool) (float64, bool, float64) {
	if fail {
		return 0, false, 0
	}
	return 1.5, true, 1.5
}

func r_fbfc(fail bool) (float64, bool, float64) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 1.5, true, 1.5
}

func r_fbg(fail bool) (float64, bool, float32) {
	if fail {
		return 0, false, 0
	}
	return 1.5, true, 2.5
}

func r_fbgc(fail bool) (float64, bool, float32) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 1.5, true, 2.5
}

func r_fbi(fail bool) (float64, bool, int) {
	if fail {
		return 0, false, 0
	}
	return 1.5, true, 3
}

func r_fbic(fail bool) (float64, bool, int) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 1.5, true, 3
}

func r_fbb(fail bool) (float64, bool, bool) {
	if fail {
		return 0, false, false
	}
	return 1.5, true, true
}

func r_fbbc(fail bool) (float64, bool, bool) {
	if _, err := src(fail); err != nil {
		return 0, false, false
	}
	return 1.5, true, true
}

func r_fbe(fail bool) (float64, bool, error) {
	if fail {
		return 0, false, errX
	}
	return 1.5, true, nil
}

func r_fbec(fail bool) (float64, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, false, errX
	}
	return 1.5, true, nil
}

func r_fbh(fail bool) (float64, bool, int8) {
	if fail {
		return 0, false, 0
	}
	return 1.5, true, -4
}

func r_fbhc(fail bool) (float64, bool, int8) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 1.5, true, -4
}

func r_fes(fail bool) (float64, error, string) {
	if fail {
		return 0, errX, ""
	}
	return 1.5, nil, "s"
}

func r_fesc(fail bool) (float64, error, string) {
	if _, err := src(fail); err != nil {
		return 0, errX, ""
	}
	return 1.5, nil, "s"
}

func r_fef(fail bool) (float64, error, float64) {
	if fail {
		return 0, errX, 0
	}
	return 1.5, nil, 1.5
}

func r_fefc(fail bool) (float64, error, float64) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 1.5, nil, 1.5
}

func r_feg(fail bool) (float64, error, float32) {
	if fail {
		return 0, errX, 0
	}
	return 1.5, nil, 2.5
}

func r_fegc(fail bool) (float64, error, float32) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 1.5, nil, 2.5
}

func r_fei(fail bool) (float64, error, int) {
	if fail {
		return 0, errX, 0
	}
	return 1.5, nil, 3
}

func r_feic(fail bool) (float64, error, int) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 1.5, nil, 3
}

func r_feb(fail bool) (float64, error, bool) {
	if fail {
		return 0, errX, false
	}
	return 1.5, nil, true
}

func r_febc(fail bool) (float64, error, bool) {
	if _, err := src(fail); err != nil {
		return 0, errX, false
	}
	return 1.5, nil, true
}

func r_fee(fail bool) (float64, error, error) {
	if fail {
		return 0, errX, errX
	}
	return 1.5, nil, nil
}

func r_feec(fail bool) (float64, error, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, errX
	}
	return 1.5, nil, nil
}

func r_feh(fail bool) (float64, error, int8) {
	if fail {
		return 0, errX, 0
	}
	return 1.5, nil, -4
}

func r_fehc(fail bool) (float64, error, int8) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 1.5, nil, -4
}

func r_fhs(fail bool) (float64, int8, string) {
	if fail {
		return 0, 0, ""
	}
	return 1.5, -4, "s"
}

func r_fhsc(fail bool) (float64, int8, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 1.5, -4, "s"
}

func r_fhf(fail bool) (float64, int8, float64) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, -4, 1.5
}

func r_fhfc(fail bool) (float64, int8, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, -4, 1.5
}

func r_fhg(fail bool) (float64, int8, float32) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, -4, 2.5
}

func r_fhgc(fail bool) (float64, int8, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, -4, 2.5
}

func r_fhi(fail bool) (float64, int8, int) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, -4, 3
}

func r_fhic(fail bool) (float64, int8, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, -4, 3
}

func r_fhb(fail bool) (float64, int8, bool) {
	if fail {
		return 0, 0, false
	}
	return 1.5, -4, true
}

func r_fhbc(fail bool) (float64, int8, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 1.5, -4, true
}

func r_fhe(fail bool) (float64, int8, error) {
	if fail {
		return 0, 0, errX
	}
	return 1.5, -4, nil
}

func r_fhec(fail bool) (float64, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 1.5, -4, nil
}

func r_fhh(fail bool) (float64, int8, int8) {
	if fail {
		return 0, 0, 0
	}
	return 1.5, -4, -4
}

func r_fhhc(fail bool) (float64, int8, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 1.5, -4, -4
}

func r_gss(fail bool) (float32, string, string) {
	if fail {
		return 0, "", ""
	}
	return 2.5, "s", "s"
}

func r_gssc(fail bool) (float32, string, string) {
	if _, err := src(fail); err != nil {
		return 0, "", ""
	}
	return 2.5, "s", "s"
}

func r_gsf(fail bool) (float32, string, float64) {
	if fail {
		return 0, "", 0
	}
	return 2.5, "s", 1.5
}

func r_gsfc(fail bool) (float32, string, float64) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 2.5, "s", 1.5
}

func r_gsg(fail bool) (float32, string, float32) {
	if fail {
		return 0, "", 0
	}
	return 2.5, "s", 2.5
}

func r_gsgc(fail bool) (float32, string, float32) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 2.5, "s", 2.5
}

func r_gsi(fail bool) (float32, string, int) {
	if fail {
		return 0, "", 0
	}
	return 2.5, "s", 3
}

func r_gsic(fail bool) (float32, string, int) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 2.5, "s", 3
}

func r_gsb(fail bool) (float32, string, bool) {
	if fail {
		return 0, "", false
	}
	return 2.5, "s", true
}

func r_gsbc(fail bool) (float32, string, bool) {
	if _, err := src(fail); err != nil {
		return 0, "", false
	}
	return 2.5, "s", true
}

func r_gse(fail bool) (float32, string, error) {
	if fail {
		return 0, "", errX
	}
	return 2.5, "s", nil
}

func r_gsec(fail bool) (float32, string, error) {
	if _, err := src(fail); err != nil {
		return 0, "", errX
	}
	return 2.5, "s", nil
}

func r_gsh(fail bool) (float32, string, int8) {
	if fail {
		return 0, "", 0
	}
	return 2.5, "s", -4
}

func r_gshc(fail bool) (float32, string, int8) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 2.5, "s", -4
}

func r_gfs(fail bool) (float32, float64, string) {
	if fail {
		return 0, 0, ""
	}
	return 2.5, 1.5, "s"
}

func r_gfsc(fail bool) (float32, float64, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 2.5, 1.5, "s"
}

func r_gff(fail bool) (float32, float64, float64) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 1.5, 1.5
}

func r_gffc(fail bool) (float32, float64, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 1.5, 1.5
}

func r_gfg(fail bool) (float32, float64, float32) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 1.5, 2.5
}

func r_gfgc(fail bool) (float32, float64, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 1.5, 2.5
}

func r_gfi(fail bool) (float32, float64, int) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 1.5, 3
}

func r_gfic(fail bool) (float32, float64, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 1.5, 3
}

func r_gfb(fail bool) (float32, float64, bool) {
	if fail {
		return 0, 0, false
	}
	return 2.5, 1.5, true
}

func r_gfbc(fail bool) (float32, float64, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 2.5, 1.5, true
}

func r_gfe(fail bool) (float32, float64, error) {
	if fail {
		return 0, 0, errX
	}
	return 2.5, 1.5, nil
}

func r_gfec(fail bool) (float32, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 2.5, 1.5, nil
}

func r_gfh(fail bool) (float32, float64, int8) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 1.5, -4
}

func r_gfhc(fail bool) (float32, float64, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 1.5, -4
}

func r_ggs(fail bool) (float32, float32, string) {
	if fail {
		return 0, 0, ""
	}
	return 2.5, 2.5, "s"
}

func r_ggsc(fail bool) (float32, float32, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 2.5, 2.5, "s"
}

func r_ggf(fail bool) (float32, float32, float64) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 2.5, 1.5
}

func r_ggfc(fail bool) (float32, float32, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 2.5, 1.5
}

func r_ggg(fail bool) (float32, float32, float32) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 2.5, 2.5
}

func r_gggc(fail bool) (float32, float32, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 2.5, 2.5
}

func r_ggi(fail bool) (float32, float32, int) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 2.5, 3
}

func r_ggic(fail bool) (float32, float32, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 2.5, 3
}

func r_ggb(fail bool) (float32, float32, bool) {
	if fail {
		return 0, 0, false
	}
	return 2.5, 2.5, true
}

func r_ggbc(fail bool) (float32, float32, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 2.5, 2.5, true
}

func r_gge(fail bool) (float32, float32, error) {
	if fail {
		return 0, 0, errX
	}
	return 2.5, 2.5, nil
}

func r_ggec(fail bool) (float32, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 2.5, 2.5, nil
}

func r_ggh(fail bool) (float32, float32, int8) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 2.5, -4
}

func r_gghc(fail bool) (float32, float32, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 2.5, -4
}

func r_gis(fail bool) (float32, int, string) {
	if fail {
		return 0, 0, ""
	}
	return 2.5, 3, "s"
}

func r_gisc(fail bool) (float32, int, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 2.5, 3, "s"
}

func r_gif(fail bool) (float32, int, float64) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 3, 1.5
}

func r_gifc(fail bool) (float32, int, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 3, 1.5
}

func r_gig(fail bool) (float32, int, float32) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 3, 2.5
}

func r_gigc(fail bool) (float32, int, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 3, 2.5
}

func r_gii(fail bool) (float32, int, int) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 3, 3
}

func r_giic(fail bool) (float32, int, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 3, 3
}

func r_gib(fail bool) (float32, int, bool) {
	if fail {
		return 0, 0, false
	}
	return 2.5, 3, true
}

func r_gibc(fail bool) (float32, int, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 2.5, 3, true
}

func r_gie(fail bool) (float32, int, error) {
	if fail {
		return 0, 0, errX
	}
	return 2.5, 3, nil
}

func r_giec(fail bool) (float32, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 2.5, 3, nil
}

func r_gih(fail bool) (float32, int, int8) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, 3, -4
}

func r_gihc(fail bool) (float32, int, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, 3, -4
}

func r_gbs(fail bool) (float32, bool, string) {
	if fail {
		return 0, false, ""
	}
	return 2.5, true, "s"
}

func r_gbsc(fail bool) (float32, bool, string) {
	if _, err := src(fail); err != nil {
		return 0, false, ""
	}
	return 2.5, true, "s"
}

func r_gbf(fail bool) (float32, bool, float64) {
	if fail {
		return 0, false, 0
	}
	return 2.5, true, 1.5
}

func r_gbfc(fail bool) (float32, bool, float64) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 2.5, true, 1.5
}

func r_gbg(fail bool) (float32, bool, float32) {
	if fail {
		return 0, false, 0
	}
	return 2.5, true, 2.5
}

func r_gbgc(fail bool) (float32, bool, float32) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 2.5, true, 2.5
}

func r_gbi(fail bool) (float32, bool, int) {
	if fail {
		return 0, false, 0
	}
	return 2.5, true, 3
}

func r_gbic(fail bool) (float32, bool, int) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 2.5, true, 3
}

func r_gbb(fail bool) (float32, bool, bool) {
	if fail {
		return 0, false, false
	}
	return 2.5, true, true
}

func r_gbbc(fail bool) (float32, bool, bool) {
	if _, err := src(fail); err != nil {
		return 0, false, false
	}
	return 2.5, true, true
}

func r_gbe(fail bool) (float32, bool, error) {
	if fail {
		return 0, false, errX
	}
	return 2.5, true, nil
}

func r_gbec(fail bool) (float32, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, false, errX
	}
	return 2.5, true, nil
}

func r_gbh(fail bool) (float32, bool, int8) {
	if fail {
		return 0, false, 0
	}
	return 2.5, true, -4
}

func r_gbhc(fail bool) (float32, bool, int8) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 2.5, true, -4
}

func r_ges(fail bool) (float32, error, string) {
	if fail {
		return 0, errX, ""
	}
	return 2.5, nil, "s"
}

func r_gesc(fail bool) (float32, error, string) {
	if _, err := src(fail); err != nil {
		return 0, errX, ""
	}
	return 2.5, nil, "s"
}

func r_gef(fail bool) (float32, error, float64) {
	if fail {
		return 0, errX, 0
	}
	return 2.5, nil, 1.5
}

func r_gefc(fail bool) (float32, error, float64) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 2.5, nil, 1.5
}

func r_geg(fail bool) (float32, error, float32) {
	if fail {
		return 0, errX, 0
	}
	return 2.5, nil, 2.5
}

func r_gegc(fail bool) (float32, error, float32) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 2.5, nil, 2.5
}

func r_gei(fail bool) (float32, error, int) {
	if fail {
		return 0, errX, 0
	}
	return 2.5, nil, 3
}

func r_geic(fail bool) (float32, error, int) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 2.5, nil, 3
}

func r_geb(fail bool) (float32, error, bool) {
	if fail {
		return 0, errX, false
	}
	return 2.5, nil, true
}

func r_gebc(fail bool) (float32, error, bool) {
	if _, err := src(fail); err != nil {
		return 0, errX, false
	}
	return 2.5, nil, true
}

func r_gee(fail bool) (float32, error, error) {
	if fail {
		return 0, errX, errX
	}
	return 2.5, nil, nil
}

func r_geec(fail bool) (float32, error, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, errX
	}
	return 2.5, nil, nil
}

func r_geh(fail bool) (float32, error, int8) {
	if fail {
		return 0, errX, 0
	}
	return 2.5, nil, -4
}

func r_gehc(fail bool) (float32, error, int8) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 2.5, nil, -4
}

func r_ghs(fail bool) (float32, int8, string) {
	if fail {
		return 0, 0, ""
	}
	return 2.5, -4, "s"
}

func r_ghsc(fail bool) (float32, int8, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 2.5, -4, "s"
}

func r_ghf(fail bool) (float32, int8, float64) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, -4, 1.5
}

func r_ghfc(fail bool) (float32, int8, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, -4, 1.5
}

func r_ghg(fail bool) (float32, int8, float32) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, -4, 2.5
}

func r_ghgc(fail bool) (float32, int8, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, -4, 2.5
}

func r_ghi(fail bool) (float32, int8, int) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, -4, 3
}

func r_ghic(fail bool) (float32, int8, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, -4, 3
}

func r_ghb(fail bool) (float32, int8, bool) {
	if fail {
		return 0, 0, false
	}
	return 2.5, -4, true
}

func r_ghbc(fail bool) (float32, int8, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 2.5, -4, true
}

func r_ghe(fail bool) (float32, int8, error) {
	if fail {
		return 0, 0, errX
	}
	return 2.5, -4, nil
}

func r_ghec(fail bool) (float32, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 2.5, -4, nil
}

func r_ghh(fail bool) (float32, int8, int8) {
	if fail {
		return 0, 0, 0
	}
	return 2.5, -4, -4
}

func r_ghhc(fail bool) (float32, int8, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 2.5, -4, -4
}

func r_iss(fail bool) (int, string, string) {
	if fail {
		return 0, "", ""
	}
	return 3, "s", "s"
}

func r_issc(fail bool) (int, string, string) {
	if _, err := src(fail); err != nil {
		return 0, "", ""
	}
	return 3, "s", "s"
}

func r_isf(fail bool) (int, string, float64) {
	if fail {
		return 0, "", 0
	}
	return 3, "s", 1.5
}

func r_isfc(fail bool) (int, string, float64) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 3, "s", 1.5
}

func r_isg(fail bool) (int, string, float32) {
	if fail {
		return 0, "", 0
	}
	return 3, "s", 2.5
}

func r_isgc(fail bool) (int, string, float32) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 3, "s", 2.5
}

func r_isi(fail bool) (int, string, int) {
	if fail {
		return 0, "", 0
	}
	return 3, "s", 3
}

func r_isic(fail bool) (int, string, int) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 3, "s", 3
}

func r_isb(fail bool) (int, string, bool) {
	if fail {
		return 0, "", false
	}
	return 3, "s", true
}

func r_isbc(fail bool) (int, string, bool) {
	if _, err := src(fail); err != nil {
		return 0, "", false
	}
	return 3, "s", true
}

func r_ise(fail bool) (int, string, error) {
	if fail {
		return 0, "", errX
	}
	return 3, "s", nil
}

func r_isec(fail bool) (int, string, error) {
	if _, err := src(fail); err != nil {
		return 0, "", errX
	}
	return 3, "s", nil
}

func r_ish(fail bool) (int, string, int8) {
	if fail {
		return 0, "", 0
	}
	return 3, "s", -4
}

func r_ishc(fail bool) (int, string, int8) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return 3, "s", -4
}

func r_ifs(fail bool) (int, float64, string) {
	if fail {
		return 0, 0, ""
	}
	return 3, 1.5, "s"
}

func r_ifsc(fail bool) (int, float64, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 3, 1.5, "s"
}

func r_iff(fail bool) (int, float64, float64) {
	if fail {
		return 0, 0, 0
	}
	return 3, 1.5, 1.5
}

func r_iffc(fail bool) (int, float64, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 1.5, 1.5
}

func r_ifg(fail bool) (int, float64, float32) {
	if fail {
		return 0, 0, 0
	}
	return 3, 1.5, 2.5
}

func r_ifgc(fail bool) (int, float64, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 1.5, 2.5
}

func r_ifi(fail bool) (int, float64, int) {
	if fail {
		return 0, 0, 0
	}
	return 3, 1.5, 3
}

func r_ific(fail bool) (int, float64, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 1.5, 3
}

func r_ifb(fail bool) (int, float64, bool) {
	if fail {
		return 0, 0, false
	}
	return 3, 1.5, true
}

func r_ifbc(fail bool) (int, float64, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 3, 1.5, true
}

func r_ife(fail bool) (int, float64, error) {
	if fail {
		return 0, 0, errX
	}
	return 3, 1.5, nil
}

func r_ifec(fail bool) (int, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 3, 1.5, nil
}

func r_ifh(fail bool) (int, float64, int8) {
	if fail {
		return 0, 0, 0
	}
	return 3, 1.5, -4
}

func r_ifhc(fail bool) (int, float64, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 1.5, -4
}

func r_igs(fail bool) (int, float32, string) {
	if fail {
		return 0, 0, ""
	}
	return 3, 2.5, "s"
}

func r_igsc(fail bool) (int, float32, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 3, 2.5, "s"
}

func r_igf(fail bool) (int, float32, float64) {
	if fail {
		return 0, 0, 0
	}
	return 3, 2.5, 1.5
}

func r_igfc(fail bool) (int, float32, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 2.5, 1.5
}

func r_igg(fail bool) (int, float32, float32) {
	if fail {
		return 0, 0, 0
	}
	return 3, 2.5, 2.5
}

func r_iggc(fail bool) (int, float32, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 2.5, 2.5
}

func r_igi(fail bool) (int, float32, int) {
	if fail {
		return 0, 0, 0
	}
	return 3, 2.5, 3
}

func r_igic(fail bool) (int, float32, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 2.5, 3
}

func r_igb(fail bool) (int, float32, bool) {
	if fail {
		return 0, 0, false
	}
	return 3, 2.5, true
}

func r_igbc(fail bool) (int, float32, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 3, 2.5, true
}

func r_ige(fail bool) (int, float32, error) {
	if fail {
		return 0, 0, errX
	}
	return 3, 2.5, nil
}

func r_igec(fail bool) (int, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 3, 2.5, nil
}

func r_igh(fail bool) (int, float32, int8) {
	if fail {
		return 0, 0, 0
	}
	return 3, 2.5, -4
}

func r_ighc(fail bool) (int, float32, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 2.5, -4
}

func r_iis(fail bool) (int, int, string) {
	if fail {
		return 0, 0, ""
	}
	return 3, 3, "s"
}

func r_iisc(fail bool) (int, int, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 3, 3, "s"
}

func r_iif(fail bool) (int, int, float64) {
	if fail {
		return 0, 0, 0
	}
	return 3, 3, 1.5
}

func r_iifc(fail bool) (int, int, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 3, 1.5
}

func r_iig(fail bool) (int, int, float32) {
	if fail {
		return 0, 0, 0
	}
	return 3, 3, 2.5
}

func r_iigc(fail bool) (int, int, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 3, 2.5
}

func r_iii(fail bool) (int, int, int) {
	if fail {
		return 0, 0, 0
	}
	return 3, 3, 3
}

func r_iiic(fail bool) (int, int, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 3, 3
}

func r_iib(fail bool) (int, int, bool) {
	if fail {
		return 0, 0, false
	}
	return 3, 3, true
}

func r_iibc(fail bool) (int, int, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 3, 3, true
}

func r_iie(fail bool) (int, int, error) {
	if fail {
		return 0, 0, errX
	}
	return 3, 3, nil
}

func r_iiec(fail bool) (int, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 3, 3, nil
}

func r_iih(fail bool) (int, int, int8) {
	if fail {
		return 0, 0, 0
	}
	return 3, 3, -4
}

func r_iihc(fail bool) (int, int, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, 3, -4
}

func r_ibs(fail bool) (int, bool, string) {
	if fail {
		return 0, false, ""
	}
	return 3, true, "s"
}

func r_ibsc(fail bool) (int, bool, string) {
	if _, err := src(fail); err != nil {
		return 0, false, ""
	}
	return 3, true, "s"
}

func r_ibf(fail bool) (int, bool, float64) {
	if fail {
		return 0, false, 0
	}
	return 3, true, 1.5
}

func r_ibfc(fail bool) (int, bool, float64) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 3, true, 1.5
}

func r_ibg(fail bool) (int, bool, float32) {
	if fail {
		return 0, false, 0
	}
	return 3, true, 2.5
}

func r_ibgc(fail bool) (int, bool, float32) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 3, true, 2.5
}

func r_ibi(fail bool) (int, bool, int) {
	if fail {
		return 0, false, 0
	}
	return 3, true, 3
}

func r_ibic(fail bool) (int, bool, int) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 3, true, 3
}

func r_ibb(fail bool) (int, bool, bool) {
	if fail {
		return 0, false, false
	}
	return 3, true, true
}

func r_ibbc(fail bool) (int, bool, bool) {
	if _, err := src(fail); err != nil {
		return 0, false, false
	}
	return 3, true, true
}

func r_ibe(fail bool) (int, bool, error) {
	if fail {
		return 0, false, errX
	}
	return 3, true, nil
}

func r_ibec(fail bool) (int, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, false, errX
	}
	return 3, true, nil
}

func r_ibh(fail bool) (int, bool, int8) {
	if fail {
		return 0, false, 0
	}
	return 3, true, -4
}

func r_ibhc(fail bool) (int, bool, int8) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return 3, true, -4
}

func r_ies(fail bool) (int, error, string) {
	if fail {
		return 0, errX, ""
	}
	return 3, nil, "s"
}

func r_iesc(fail bool) (int, error, string) {
	if _, err := src(fail); err != nil {
		return 0, errX, ""
	}
	return 3, nil, "s"
}

func r_ief(fail bool) (int, error, float64) {
	if fail {
		return 0, errX, 0
	}
	return 3, nil, 1.5
}

func r_iefc(fail bool) (int, error, float64) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 3, nil, 1.5
}

func r_ieg(fail bool) (int, error, float32) {
	if fail {
		return 0, errX, 0
	}
	return 3, nil, 2.5
}

func r_iegc(fail bool) (int, error, float32) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 3, nil, 2.5
}

func r_iei(fail bool) (int, error, int) {
	if fail {
		return 0, errX, 0
	}
	return 3, nil, 3
}

func r_ieic(fail bool) (int, error, int) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 3, nil, 3
}

func r_ieb(fail bool) (int, error, bool) {
	if fail {
		return 0, errX, false
	}
	return 3, nil, true
}

func r_iebc(fail bool) (int, error, bool) {
	if _, err := src(fail); err != nil {
		return 0, errX, false
	}
	return 3, nil, true
}

func r_iee(fail bool) (int, error, error) {
	if fail {
		return 0, errX, errX
	}
	return 3, nil, nil
}

func r_ieec(fail bool) (int, error, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, errX
	}
	return 3, nil, nil
}

func r_ieh(fail bool) (int, error, int8) {
	if fail {
		return 0, errX, 0
	}
	return 3, nil, -4
}

func r_iehc(fail bool) (int, error, int8) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return 3, nil, -4
}

func r_ihs(fail bool) (int, int8, string) {
	if fail {
		return 0, 0, ""
	}
	return 3, -4, "s"
}

func r_ihsc(fail bool) (int, int8, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return 3, -4, "s"
}

func r_ihf(fail bool) (int, int8, float64) {
	if fail {
		return 0, 0, 0
	}
	return 3, -4, 1.5
}

func r_ihfc(fail bool) (int, int8, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, -4, 1.5
}

func r_ihg(fail bool) (int, int8, float32) {
	if fail {
		return 0, 0, 0
	}
	return 3, -4, 2.5
}

func r_ihgc(fail bool) (int, int8, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, -4, 2.5
}

func r_ihi(fail bool) (int, int8, int) {
	if fail {
		return 0, 0, 0
	}
	return 3, -4, 3
}

func r_ihic(fail bool) (int, int8, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, -4, 3
}

func r_ihb(fail bool) (int, int8, bool) {
	if fail {
		return 0, 0, false
	}
	return 3, -4, true
}

func r_ihbc(fail bool) (int, int8, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return 3, -4, true
}

func r_ihe(fail bool) (int, int8, error) {
	if fail {
		return 0, 0, errX
	}
	return 3, -4, nil
}

func r_ihec(fail bool) (int, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return 3, -4, nil
}

func r_ihh(fail bool) (int, int8, int8) {
	if fail {
		return 0, 0, 0
	}
	return 3, -4, -4
}

func r_ihhc(fail bool) (int, int8, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return 3, -4, -4
}

func r_bss(fail bool) (bool, string, string) {
	if fail {
		return false, "", ""
	}
	return true, "s", "s"
}

func r_bssc(fail bool) (bool, string, string) {
	if _, err := src(fail); err != nil {
		return false, "", ""
	}
	return true, "s", "s"
}

func r_bsf(fail bool) (bool, string, float64) {
	if fail {
		return false, "", 0
	}
	return true, "s", 1.5
}

func r_bsfc(fail bool) (bool, string, float64) {
	if _, err := src(fail); err != nil {
		return false, "", 0
	}
	return true, "s", 1.5
}

func r_bsg(fail bool) (bool, string, float32) {
	if fail {
		return false, "", 0
	}
	return true, "s", 2.5
}

func r_bsgc(fail bool) (bool, string, float32) {
	if _, err := src(fail); err != nil {
		return false, "", 0
	}
	return true, "s", 2.5
}

func r_bsi(fail bool) (bool, string, int) {
	if fail {
		return false, "", 0
	}
	return true, "s", 3
}

func r_bsic(fail bool) (bool, string, int) {
	if _, err := src(fail); err != nil {
		return false, "", 0
	}
	return true, "s", 3
}

func r_bsb(fail bool) (bool, string, bool) {
	if fail {
		return false, "", false
	}
	return true, "s", true
}

func r_bsbc(fail bool) (bool, string, bool) {
	if _, err := src(fail); err != nil {
		return false, "", false
	}
	return true, "s", true
}

func r_bse(fail bool) (bool, string, error) {
	if fail {
		return false, "", errX
	}
	return true, "s", nil
}

func r_bsec(fail bool) (bool, string, error) {
	if _, err := src(fail); err != nil {
		return false, "", errX
	}
	return true, "s", nil
}

func r_bsh(fail bool) (bool, string, int8) {
	if fail {
		return false, "", 0
	}
	return true, "s", -4
}

func r_bshc(fail bool) (bool, string, int8) {
	if _, err := src(fail); err != nil {
		return false, "", 0
	}
	return true, "s", -4
}

func r_bfs(fail bool) (bool, float64, string) {
	if fail {
		return false, 0, ""
	}
	return true, 1.5, "s"
}

func r_bfsc(fail bool) (bool, float64, string) {
	if _, err := src(fail); err != nil {
		return false, 0, ""
	}
	return true, 1.5, "s"
}

func r_bff(fail bool) (bool, float64, float64) {
	if fail {
		return false, 0, 0
	}
	return true, 1.5, 1.5
}

func r_bffc(fail bool) (bool, float64, float64) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 1.5, 1.5
}

func r_bfg(fail bool) (bool, float64, float32) {
	if fail {
		return false, 0, 0
	}
	return true, 1.5, 2.5
}

func r_bfgc(fail bool) (bool, float64, float32) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 1.5, 2.5
}

func r_bfi(fail bool) (bool, float64, int) {
	if fail {
		return false, 0, 0
	}
	return true, 1.5, 3
}

func r_bfic(fail bool) (bool, float64, int) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 1.5, 3
}

func r_bfb(fail bool) (bool, float64, bool) {
	if fail {
		return false, 0, false
	}
	return true, 1.5, true
}

func r_bfbc(fail bool) (bool, float64, bool) {
	if _, err := src(fail); err != nil {
		return false, 0, false
	}
	return true, 1.5, true
}

func r_bfe(fail bool) (bool, float64, error) {
	if fail {
		return false, 0, errX
	}
	return true, 1.5, nil
}

func r_bfec(fail bool) (bool, float64, error) {
	if _, err := src(fail); err != nil {
		return false, 0, errX
	}
	return true, 1.5, nil
}

func r_bfh(fail bool) (bool, float64, int8) {
	if fail {
		return false, 0, 0
	}
	return true, 1.5, -4
}

func r_bfhc(fail bool) (bool, float64, int8) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 1.5, -4
}

func r_bgs(fail bool) (bool, float32, string) {
	if fail {
		return false, 0, ""
	}
	return true, 2.5, "s"
}

func r_bgsc(fail bool) (bool, float32, string) {
	if _, err := src(fail); err != nil {
		return false, 0, ""
	}
	return true, 2.5, "s"
}

func r_bgf(fail bool) (bool, float32, float64) {
	if fail {
		return false, 0, 0
	}
	return true, 2.5, 1.5
}

func r_bgfc(fail bool) (bool, float32, float64) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 2.5, 1.5
}

func r_bgg(fail bool) (bool, float32, float32) {
	if fail {
		return false, 0, 0
	}
	return true, 2.5, 2.5
}

func r_bggc(fail bool) (bool, float32, float32) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 2.5, 2.5
}

func r_bgi(fail bool) (bool, float32, int) {
	if fail {
		return false, 0, 0
	}
	return true, 2.5, 3
}

func r_bgic(fail bool) (bool, float32, int) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 2.5, 3
}

func r_bgb(fail bool) (bool, float32, bool) {
	if fail {
		return false, 0, false
	}
	return true, 2.5, true
}

func r_bgbc(fail bool) (bool, float32, bool) {
	if _, err := src(fail); err != nil {
		return false, 0, false
	}
	return true, 2.5, true
}

func r_bge(fail bool) (bool, float32, error) {
	if fail {
		return false, 0, errX
	}
	return true, 2.5, nil
}

func r_bgec(fail bool) (bool, float32, error) {
	if _, err := src(fail); err != nil {
		return false, 0, errX
	}
	return true, 2.5, nil
}

func r_bgh(fail bool) (bool, float32, int8) {
	if fail {
		return false, 0, 0
	}
	return true, 2.5, -4
}

func r_bghc(fail bool) (bool, float32, int8) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 2.5, -4
}

func r_bis(fail bool) (bool, int, string) {
	if fail {
		return false, 0, ""
	}
	return true, 3, "s"
}

func r_bisc(fail bool) (bool, int, string) {
	if _, err := src(fail); err != nil {
		return false, 0, ""
	}
	return true, 3, "s"
}

func r_bif(fail bool) (bool, int, float64) {
	if fail {
		return false, 0, 0
	}
	return true, 3, 1.5
}

func r_bifc(fail bool) (bool, int, float64) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 3, 1.5
}

func r_big(fail bool) (bool, int, float32) {
	if fail {
		return false, 0, 0
	}
	return true, 3, 2.5
}

func r_bigc(fail bool) (bool, int, float32) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 3, 2.5
}

func r_bii(fail bool) (bool, int, int) {
	if fail {
		return false, 0, 0
	}
	return true, 3, 3
}

func r_biic(fail bool) (bool, int, int) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 3, 3
}

func r_bib(fail bool) (bool, int, bool) {
	if fail {
		return false, 0, false
	}
	return true, 3, true
}

func r_bibc(fail bool) (bool, int, bool) {
	if _, err := src(fail); err != nil {
		return false, 0, false
	}
	return true, 3, true
}

func r_bie(fail bool) (bool, int, error) {
	if fail {
		return false, 0, errX
	}
	return true, 3, nil
}

func r_biec(fail bool) (bool, int, error) {
	if _, err := src(fail); err != nil {
		return false, 0, errX
	}
	return true, 3, nil
}

func r_bih(fail bool) (bool, int, int8) {
	if fail {
		return false, 0, 0
	}
	return true, 3, -4
}

func r_bihc(fail bool) (bool, int, int8) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, 3, -4
}

func r_bbs(fail bool) (bool, bool, string) {
	if fail {
		return false, false, ""
	}
	return true, true, "s"
}

func r_bbsc(fail bool) (bool, bool, string) {
	if _, err := src(fail); err != nil {
		return false, false, ""
	}
	return true, true, "s"
}

func r_bbf(fail bool) (bool, bool, float64) {
	if fail {
		return false, false, 0
	}
	return true, true, 1.5
}

func r_bbfc(fail bool) (bool, bool, float64) {
	if _, err := src(fail); err != nil {
		return false, false, 0
	}
	return true, true, 1.5
}

func r_bbg(fail bool) (bool, bool, float32) {
	if fail {
		return false, false, 0
	}
	return true, true, 2.5
}

func r_bbgc(fail bool) (bool, bool, float32) {
	if _, err := src(fail); err != nil {
		return false, false, 0
	}
	return true, true, 2.5
}

func r_bbi(fail bool) (bool, bool, int) {
	if fail {
		return false, false, 0
	}
	return true, true, 3
}

func r_bbic(fail bool) (bool, bool, int) {
	if _, err := src(fail); err != nil {
		return false, false, 0
	}
	return true, true, 3
}

func r_bbb(fail bool) (bool, bool, bool) {
	if fail {
		return false, false, false
	}
	return true, true, true
}

func r_bbbc(fail bool) (bool, bool, bool) {
	if _, err := src(fail); err != nil {
		return false, false, false
	}
	return true, true, true
}

func r_bbe(fail bool) (bool, bool, error) {
	if fail {
		return false, false, errX
	}
	return true, true, nil
}

func r_bbec(fail bool) (bool, bool, error) {
	if _, err := src(fail); err != nil {
		return false, false, errX
	}
	return true, true, nil
}

func r_bbh(fail bool) (bool, bool, int8) {
	if fail {
		return false, false, 0
	}
	return true, true, -4
}

func r_bbhc(fail bool) (bool, bool, int8) {
	if _, err := src(fail); err != nil {
		return false, false, 0
	}
	return true, true, -4
}

func r_bes(fail bool) (bool, error, string) {
	if fail {
		return false, errX, ""
	}
	return true, nil, "s"
}

func r_besc(fail bool) (bool, error, string) {
	if _, err := src(fail); err != nil {
		return false, errX, ""
	}
	return true, nil, "s"
}

func r_bef(fail bool) (bool, error, float64) {
	if fail {
		return false, errX, 0
	}
	return true, nil, 1.5
}

func r_befc(fail bool) (bool, error, float64) {
	if _, err := src(fail); err != nil {
		return false, errX, 0
	}
	return true, nil, 1.5
}

func r_beg(fail bool) (bool, error, float32) {
	if fail {
		return false, errX, 0
	}
	return true, nil, 2.5
}

func r_begc(fail bool) (bool, error, float32) {
	if _, err := src(fail); err != nil {
		return false, errX, 0
	}
	return true, nil, 2.5
}

func r_bei(fail bool) (bool, error, int) {
	if fail {
		return false, errX, 0
	}
	return true, nil, 3
}

func r_beic(fail bool) (bool, error, int) {
	if _, err := src(fail); err != nil {
		return false, errX, 0
	}
	return true, nil, 3
}

func r_beb(fail bool) (bool, error, bool) {
	if fail {
		return false, errX, false
	}
	return true, nil, true
}

func r_bebc(fail bool) (bool, error, bool) {
	if _, err := src(fail); err != nil {
		return false, errX, false
	}
	return true, nil, true
}

func r_bee(fail bool) (bool, error, error) {
	if fail {
		return false, errX, errX
	}
	return true, nil, nil
}

func r_beec(fail bool) (bool, error, error) {
	if _, err := src(fail); err != nil {
		return false, errX, errX
	}
	return true, nil, nil
}

func r_beh(fail bool) (bool, error, int8) {
	if fail {
		return false, errX, 0
	}
	return true, nil, -4
}

func r_behc(fail bool) (bool, error, int8) {
	if _, err := src(fail); err != nil {
		return false, errX, 0
	}
	return true, nil, -4
}

func r_bhs(fail bool) (bool, int8, string) {
	if fail {
		return false, 0, ""
	}
	return true, -4, "s"
}

func r_bhsc(fail bool) (bool, int8, string) {
	if _, err := src(fail); err != nil {
		return false, 0, ""
	}
	return true, -4, "s"
}

func r_bhf(fail bool) (bool, int8, float64) {
	if fail {
		return false, 0, 0
	}
	return true, -4, 1.5
}

func r_bhfc(fail bool) (bool, int8, float64) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, -4, 1.5
}

func r_bhg(fail bool) (bool, int8, float32) {
	if fail {
		return false, 0, 0
	}
	return true, -4, 2.5
}

func r_bhgc(fail bool) (bool, int8, float32) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, -4, 2.5
}

func r_bhi(fail bool) (bool, int8, int) {
	if fail {
		return false, 0, 0
	}
	return true, -4, 3
}

func r_bhic(fail bool) (bool, int8, int) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, -4, 3
}

func r_bhb(fail bool) (bool, int8, bool) {
	if fail {
		return false, 0, false
	}
	return true, -4, true
}

func r_bhbc(fail bool) (bool, int8, bool) {
	if _, err := src(fail); err != nil {
		return false, 0, false
	}
	return true, -4, true
}

func r_bhe(fail bool) (bool, int8, error) {
	if fail {
		return false, 0, errX
	}
	return true, -4, nil
}

func r_bhec(fail bool) (bool, int8, error) {
	if _, err := src(fail); err != nil {
		return false, 0, errX
	}
	return true, -4, nil
}

func r_bhh(fail bool) (bool, int8, int8) {
	if fail {
		return false, 0, 0
	}
	return true, -4, -4
}

func r_bhhc(fail bool) (bool, int8, int8) {
	if _, err := src(fail); err != nil {
		return false, 0, 0
	}
	return true, -4, -4
}

func r_ess(fail bool) (error, string, string) {
	if fail {
		return errX, "", ""
	}
	return nil, "s", "s"
}

func r_essc(fail bool) (error, string, string) {
	if _, err := src(fail); err != nil {
		return errX, "", ""
	}
	return nil, "s", "s"
}

func r_esf(fail bool) (error, string, float64) {
	if fail {
		return errX, "", 0
	}
	return nil, "s", 1.5
}

func r_esfc(fail bool) (error, string, float64) {
	if _, err := src(fail); err != nil {
		return errX, "", 0
	}
	return nil, "s", 1.5
}

func r_esg(fail bool) (error, string, float32) {
	if fail {
		return errX, "", 0
	}
	return nil, "s", 2.5
}

func r_esgc(fail bool) (error, string, float32) {
	if _, err := src(fail); err != nil {
		return errX, "", 0
	}
	return nil, "s", 2.5
}

func r_esi(fail bool) (error, string, int) {
	if fail {
		return errX, "", 0
	}
	return nil, "s", 3
}

func r_esic(fail bool) (error, string, int) {
	if _, err := src(fail); err != nil {
		return errX, "", 0
	}
	return nil, "s", 3
}

func r_esb(fail bool) (error, string, bool) {
	if fail {
		return errX, "", false
	}
	return nil, "s", true
}

func r_esbc(fail bool) (error, string, bool) {
	if _, err := src(fail); err != nil {
		return errX, "", false
	}
	return nil, "s", true
}

func r_ese(fail bool) (error, string, error) {
	if fail {
		return errX, "", errX
	}
	return nil, "s", nil
}

func r_esec(fail bool) (error, string, error) {
	if _, err := src(fail); err != nil {
		return errX, "", errX
	}
	return nil, "s", nil
}

func r_esh(fail bool) (error, string, int8) {
	if fail {
		return errX, "", 0
	}
	return nil, "s", -4
}

func r_eshc(fail bool) (error, string, int8) {
	if _, err := src(fail); err != nil {
		return errX, "", 0
	}
	return nil, "s", -4
}

func r_efs(fail bool) (error, float64, string) {
	if fail {
		return errX, 0, ""
	}
	return nil, 1.5, "s"
}

func r_efsc(fail bool) (error, float64, string) {
	if _, err := src(fail); err != nil {
		return errX, 0, ""
	}
	return nil, 1.5, "s"
}

func r_eff(fail bool) (error, float64, float64) {
	if fail {
		return errX, 0, 0
	}
	return nil, 1.5, 1.5
}

func r_effc(fail bool) (error, float64, float64) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 1.5, 1.5
}

func r_efg(fail bool) (error, float64, float32) {
	if fail {
		return errX, 0, 0
	}
	return nil, 1.5, 2.5
}

func r_efgc(fail bool) (error, float64, float32) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 1.5, 2.5
}

func r_efi(fail bool) (error, float64, int) {
	if fail {
		return errX, 0, 0
	}
	return nil, 1.5, 3
}

func r_efic(fail bool) (error, float64, int) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 1.5, 3
}

func r_efb(fail bool) (error, float64, bool) {
	if fail {
		return errX, 0, false
	}
	return nil, 1.5, true
}

func r_efbc(fail bool) (error, float64, bool) {
	if _, err := src(fail); err != nil {
		return errX, 0, false
	}
	return nil, 1.5, true
}

func r_efe(fail bool) (error, float64, error) {
	if fail {
		return errX, 0, errX
	}
	return nil, 1.5, nil
}

func r_efec(fail bool) (error, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, errX
	}
	return nil, 1.5, nil
}

func r_efh(fail bool) (error, float64, int8) {
	if fail {
		return errX, 0, 0
	}
	return nil, 1.5, -4
}

func r_efhc(fail bool) (error, float64, int8) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 1.5, -4
}

func r_egs(fail bool) (error, float32, string) {
	if fail {
		return errX, 0, ""
	}
	return nil, 2.5, "s"
}

func r_egsc(fail bool) (error, float32, string) {
	if _, err := src(fail); err != nil {
		return errX, 0, ""
	}
	return nil, 2.5, "s"
}

func r_egf(fail bool) (error, float32, float64) {
	if fail {
		return errX, 0, 0
	}
	return nil, 2.5, 1.5
}

func r_egfc(fail bool) (error, float32, float64) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 2.5, 1.5
}

func r_egg(fail bool) (error, float32, float32) {
	if fail {
		return errX, 0, 0
	}
	return nil, 2.5, 2.5
}

func r_eggc(fail bool) (error, float32, float32) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 2.5, 2.5
}

func r_egi(fail bool) (error, float32, int) {
	if fail {
		return errX, 0, 0
	}
	return nil, 2.5, 3
}

func r_egic(fail bool) (error, float32, int) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 2.5, 3
}

func r_egb(fail bool) (error, float32, bool) {
	if fail {
		return errX, 0, false
	}
	return nil, 2.5, true
}

func r_egbc(fail bool) (error, float32, bool) {
	if _, err := src(fail); err != nil {
		return errX, 0, false
	}
	return nil, 2.5, true
}

func r_ege(fail bool) (error, float32, error) {
	if fail {
		return errX, 0, errX
	}
	return nil, 2.5, nil
}

func r_egec(fail bool) (error, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, errX
	}
	return nil, 2.5, nil
}

func r_egh(fail bool) (error, float32, int8) {
	if fail {
		return errX, 0, 0
	}
	return nil, 2.5, -4
}

func r_eghc(fail bool) (error, float32, int8) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 2.5, -4
}

func r_eis(fail bool) (error, int, string) {
	if fail {
		return errX, 0, ""
	}
	return nil, 3, "s"
}

func r_eisc(fail bool) (error, int, string) {
	if _, err := src(fail); err != nil {
		return errX, 0, ""
	}
	return nil, 3, "s"
}

func r_eif(fail bool) (error, int, float64) {
	if fail {
		return errX, 0, 0
	}
	return nil, 3, 1.5
}

func r_eifc(fail bool) (error, int, float64) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 3, 1.5
}

func r_eig(fail bool) (error, int, float32) {
	if fail {
		return errX, 0, 0
	}
	return nil, 3, 2.5
}

func r_eigc(fail bool) (error, int, float32) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 3, 2.5
}

func r_eii(fail bool) (error, int, int) {
	if fail {
		return errX, 0, 0
	}
	return nil, 3, 3
}

func r_eiic(fail bool) (error, int, int) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 3, 3
}

func r_eib(fail bool) (error, int, bool) {
	if fail {
		return errX, 0, false
	}
	return nil, 3, true
}

func r_eibc(fail bool) (error, int, bool) {
	if _, err := src(fail); err != nil {
		return errX, 0, false
	}
	return nil, 3, true
}

func r_eie(fail bool) (error, int, error) {
	if fail {
		return errX, 0, errX
	}
	return nil, 3, nil
}

func r_eiec(fail bool) (error, int, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, errX
	}
	return nil, 3, nil
}

func r_eih(fail bool) (error, int, int8) {
	if fail {
		return errX, 0, 0
	}
	return nil, 3, -4
}

func r_eihc(fail bool) (error, int, int8) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, 3, -4
}

func r_ebs(fail bool) (error, bool, string) {
	if fail {
		return errX, false, ""
	}
	return nil, true, "s"
}

func r_ebsc(fail bool) (error, bool, string) {
	if _, err := src(fail); err != nil {
		return errX, false, ""
	}
	return nil, true, "s"
}

func r_ebf(fail bool) (error, bool, float64) {
	if fail {
		return errX, false, 0
	}
	return nil, true, 1.5
}

func r_ebfc(fail bool) (error, bool, float64) {
	if _, err := src(fail); err != nil {
		return errX, false, 0
	}
	return nil, true, 1.5
}

func r_ebg(fail bool) (error, bool, float32) {
	if fail {
		return errX, false, 0
	}
	return nil, true, 2.5
}

func r_ebgc(fail bool) (error, bool, float32) {
	if _, err := src(fail); err != nil {
		return errX, false, 0
	}
	return nil, true, 2.5
}

func r_ebi(fail bool) (error, bool, int) {
	if fail {
		return errX, false, 0
	}
	return nil, true, 3
}

func r_ebic(fail bool) (error, bool, int) {
	if _, err := src(fail); err != nil {
		return errX, false, 0
	}
	return nil, true, 3
}

func r_ebb(fail bool) (error, bool, bool) {
	if fail {
		return errX, false, false
	}
	return nil, true, true
}

func r_ebbc(fail bool) (error, bool, bool) {
	if _, err := src(fail); err != nil {
		return errX, false, false
	}
	return nil, true, true
}

func r_ebe(fail bool) (error, bool, error) {
	if fail {
		return errX, false, errX
	}
	return nil, true, nil
}

func r_ebec(fail bool) (error, bool, error) {
	if _, err := src(fail); err != nil {
		return errX, false, errX
	}
	return nil, true, nil
}

func r_ebh(fail bool) (error, bool, int8) {
	if fail {
		return errX, false, 0
	}
	return nil, true, -4
}

func r_ebhc(fail bool) (error, bool, int8) {
	if _, err := src(fail); err != nil {
		return errX, false, 0
	}
	return nil, true, -4
}

func r_ees(fail bool) (error, error, string) {
	if fail {
		return errX, errX, ""
	}
	return nil, nil, "s"
}

func r_eesc(fail bool) (error, error, string) {
	if _, err := src(fail); err != nil {
		return errX, errX, ""
	}
	return nil, nil, "s"
}

func r_eef(fail bool) (error, error, float64) {
	if fail {
		return errX, errX, 0
	}
	return nil, nil, 1.5
}

func r_eefc(fail bool) (error, error, float64) {
	if _, err := src(fail); err != nil {
		return errX, errX, 0
	}
	return nil, nil, 1.5
}

func r_eeg(fail bool) (error, error, float32) {
	if fail {
		return errX, errX, 0
	}
	return nil, nil, 2.5
}

func r_eegc(fail bool) (error, error, float32) {
	if _, err := src(fail); err != nil {
		return errX, errX, 0
	}
	return nil, nil, 2.5
}

func r_eei(fail bool) (error, error, int) {
	if fail {
		return errX, errX, 0
	}
	return nil, nil, 3
}

func r_eeic(fail bool) (error, error, int) {
	if _, err := src(fail); err != nil {
		return errX, errX, 0
	}
	return nil, nil, 3
}

func r_eeb(fail bool) (error, error, bool) {
	if fail {
		return errX, errX, false
	}
	return nil, nil, true
}

func r_eebc(fail bool) (error, error, bool) {
	if _, err := src(fail); err != nil {
		return errX, errX, false
	}
	return nil, nil, true
}

func r_eee(fail bool) (error, error, error) {
	if fail {
		return errX, errX, errX
	}
	return nil, nil, nil
}

func r_eeec(fail bool) (error, error, error) {
	if _, err := src(fail); err != nil {
		return errX, errX, errX
	}
	return nil, nil, nil
}

func r_eeh(fail bool) (error, error, int8) {
	if fail {
		return errX, errX, 0
	}
	return nil, nil, -4
}

func r_eehc(fail bool) (error, error, int8) {
	if _, err := src(fail); err != nil {
		return errX, errX, 0
	}
	return nil, nil, -4
}

func r_ehs(fail bool) (error, int8, string) {
	if fail {
		return errX, 0, ""
	}
	return nil, -4, "s"
}

func r_ehsc(fail bool) (error, int8, string) {
	if _, err := src(fail); err != nil {
		return errX, 0, ""
	}
	return nil, -4, "s"
}

func r_ehf(fail bool) (error, int8, float64) {
	if fail {
		return errX, 0, 0
	}
	return nil, -4, 1.5
}

func r_ehfc(fail bool) (error, int8, float64) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, -4, 1.5
}

func r_ehg(fail bool) (error, int8, float32) {
	if fail {
		return errX, 0, 0
	}
	return nil, -4, 2.5
}

func r_ehgc(fail bool) (error, int8, float32) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, -4, 2.5
}

func r_ehi(fail bool) (error, int8, int) {
	if fail {
		return errX, 0, 0
	}
	return nil, -4, 3
}

func r_ehic(fail bool) (error, int8, int) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, -4, 3
}

func r_ehb(fail bool) (error, int8, bool) {
	if fail {
		return errX, 0, false
	}
	return nil, -4, true
}

func r_ehbc(fail bool) (error, int8, bool) {
	if _, err := src(fail); err != nil {
		return errX, 0, false
	}
	return nil, -4, true
}

func r_ehe(fail bool) (error, int8, error) {
	if fail {
		return errX, 0, errX
	}
	return nil, -4, nil
}

func r_ehec(fail bool) (error, int8, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, errX
	}
	return nil, -4, nil
}

func r_ehh(fail bool) (error, int8, int8) {
	if fail {
		return errX, 0, 0
	}
	return nil, -4, -4
}

func r_ehhc(fail bool) (error, int8, int8) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0
	}
	return nil, -4, -4
}

func r_hss(fail bool) (int8, string, string) {
	if fail {
		return 0, "", ""
	}
	return -4, "s", "s"
}

func r_hssc(fail bool) (int8, string, string) {
	if _, err := src(fail); err != nil {
		return 0, "", ""
	}
	return -4, "s", "s"
}

func r_hsf(fail bool) (int8, string, float64) {
	if fail {
		return 0, "", 0
	}
	return -4, "s", 1.5
}

func r_hsfc(fail bool) (int8, string, float64) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return -4, "s", 1.5
}

func r_hsg(fail bool) (int8, string, float32) {
	if fail {
		return 0, "", 0
	}
	return -4, "s", 2.5
}

func r_hsgc(fail bool) (int8, string, float32) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return -4, "s", 2.5
}

func r_hsi(fail bool) (int8, string, int) {
	if fail {
		return 0, "", 0
	}
	return -4, "s", 3
}

func r_hsic(fail bool) (int8, string, int) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return -4, "s", 3
}

func r_hsb(fail bool) (int8, string, bool) {
	if fail {
		return 0, "", false
	}
	return -4, "s", true
}

func r_hsbc(fail bool) (int8, string, bool) {
	if _, err := src(fail); err != nil {
		return 0, "", false
	}
	return -4, "s", true
}

func r_hse(fail bool) (int8, string, error) {
	if fail {
		return 0, "", errX
	}
	return -4, "s", nil
}

func r_hsec(fail bool) (int8, string, error) {
	if _, err := src(fail); err != nil {
		return 0, "", errX
	}
	return -4, "s", nil
}

func r_hsh(fail bool) (int8, string, int8) {
	if fail {
		return 0, "", 0
	}
	return -4, "s", -4
}

func r_hshc(fail bool) (int8, string, int8) {
	if _, err := src(fail); err != nil {
		return 0, "", 0
	}
	return -4, "s", -4
}

func r_hfs(fail bool) (int8, float64, string) {
	if fail {
		return 0, 0, ""
	}
	return -4, 1.5, "s"
}

func r_hfsc(fail bool) (int8, float64, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return -4, 1.5, "s"
}

func r_hff(fail bool) (int8, float64, float64) {
	if fail {
		return 0, 0, 0
	}
	return -4, 1.5, 1.5
}

func r_hffc(fail bool) (int8, float64, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 1.5, 1.5
}

func r_hfg(fail bool) (int8, float64, float32) {
	if fail {
		return 0, 0, 0
	}
	return -4, 1.5, 2.5
}

func r_hfgc(fail bool) (int8, float64, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 1.5, 2.5
}

func r_hfi(fail bool) (int8, float64, int) {
	if fail {
		return 0, 0, 0
	}
	return -4, 1.5, 3
}

func r_hfic(fail bool) (int8, float64, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 1.5, 3
}

func r_hfb(fail bool) (int8, float64, bool) {
	if fail {
		return 0, 0, false
	}
	return -4, 1.5, true
}

func r_hfbc(fail bool) (int8, float64, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return -4, 1.5, true
}

func r_hfe(fail bool) (int8, float64, error) {
	if fail {
		return 0, 0, errX
	}
	return -4, 1.5, nil
}

func r_hfec(fail bool) (int8, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return -4, 1.5, nil
}

func r_hfh(fail bool) (int8, float64, int8) {
	if fail {
		return 0, 0, 0
	}
	return -4, 1.5, -4
}

func r_hfhc(fail bool) (int8, float64, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 1.5, -4
}

func r_hgs(fail bool) (int8, float32, string) {
	if fail {
		return 0, 0, ""
	}
	return -4, 2.5, "s"
}

func r_hgsc(fail bool) (int8, float32, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return -4, 2.5, "s"
}

func r_hgf(fail bool) (int8, float32, float64) {
	if fail {
		return 0, 0, 0
	}
	return -4, 2.5, 1.5
}

func r_hgfc(fail bool) (int8, float32, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 2.5, 1.5
}

func r_hgg(fail bool) (int8, float32, float32) {
	if fail {
		return 0, 0, 0
	}
	return -4, 2.5, 2.5
}

func r_hggc(fail bool) (int8, float32, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 2.5, 2.5
}

func r_hgi(fail bool) (int8, float32, int) {
	if fail {
		return 0, 0, 0
	}
	return -4, 2.5, 3
}

func r_hgic(fail bool) (int8, float32, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 2.5, 3
}

func r_hgb(fail bool) (int8, float32, bool) {
	if fail {
		return 0, 0, false
	}
	return -4, 2.5, true
}

func r_hgbc(fail bool) (int8, float32, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return -4, 2.5, true
}

func r_hge(fail bool) (int8, float32, error) {
	if fail {
		return 0, 0, errX
	}
	return -4, 2.5, nil
}

func r_hgec(fail bool) (int8, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return -4, 2.5, nil
}

func r_hgh(fail bool) (int8, float32, int8) {
	if fail {
		return 0, 0, 0
	}
	return -4, 2.5, -4
}

func r_hghc(fail bool) (int8, float32, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 2.5, -4
}

func r_his(fail bool) (int8, int, string) {
	if fail {
		return 0, 0, ""
	}
	return -4, 3, "s"
}

func r_hisc(fail bool) (int8, int, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return -4, 3, "s"
}

func r_hif(fail bool) (int8, int, float64) {
	if fail {
		return 0, 0, 0
	}
	return -4, 3, 1.5
}

func r_hifc(fail bool) (int8, int, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 3, 1.5
}

func r_hig(fail bool) (int8, int, float32) {
	if fail {
		return 0, 0, 0
	}
	return -4, 3, 2.5
}

func r_higc(fail bool) (int8, int, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 3, 2.5
}

func r_hii(fail bool) (int8, int, int) {
	if fail {
		return 0, 0, 0
	}
	return -4, 3, 3
}

func r_hiic(fail bool) (int8, int, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 3, 3
}

func r_hib(fail bool) (int8, int, bool) {
	if fail {
		return 0, 0, false
	}
	return -4, 3, true
}

func r_hibc(fail bool) (int8, int, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return -4, 3, true
}

func r_hie(fail bool) (int8, int, error) {
	if fail {
		return 0, 0, errX
	}
	return -4, 3, nil
}

func r_hiec(fail bool) (int8, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return -4, 3, nil
}

func r_hih(fail bool) (int8, int, int8) {
	if fail {
		return 0, 0, 0
	}
	return -4, 3, -4
}

func r_hihc(fail bool) (int8, int, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, 3, -4
}

func r_hbs(fail bool) (int8, bool, string) {
	if fail {
		return 0, false, ""
	}
	return -4, true, "s"
}

func r_hbsc(fail bool) (int8, bool, string) {
	if _, err := src(fail); err != nil {
		return 0, false, ""
	}
	return -4, true, "s"
}

func r_hbf(fail bool) (int8, bool, float64) {
	if fail {
		return 0, false, 0
	}
	return -4, true, 1.5
}

func r_hbfc(fail bool) (int8, bool, float64) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return -4, true, 1.5
}

func r_hbg(fail bool) (int8, bool, float32) {
	if fail {
		return 0, false, 0
	}
	return -4, true, 2.5
}

func r_hbgc(fail bool) (int8, bool, float32) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return -4, true, 2.5
}

func r_hbi(fail bool) (int8, bool, int) {
	if fail {
		return 0, false, 0
	}
	return -4, true, 3
}

func r_hbic(fail bool) (int8, bool, int) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return -4, true, 3
}

func r_hbb(fail bool) (int8, bool, bool) {
	if fail {
		return 0, false, false
	}
	return -4, true, true
}

func r_hbbc(fail bool) (int8, bool, bool) {
	if _, err := src(fail); err != nil {
		return 0, false, false
	}
	return -4, true, true
}

func r_hbe(fail bool) (int8, bool, error) {
	if fail {
		return 0, false, errX
	}
	return -4, true, nil
}

func r_hbec(fail bool) (int8, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, false, errX
	}
	return -4, true, nil
}

func r_hbh(fail bool) (int8, bool, int8) {
	if fail {
		return 0, false, 0
	}
	return -4, true, -4
}

func r_hbhc(fail bool) (int8, bool, int8) {
	if _, err := src(fail); err != nil {
		return 0, false, 0
	}
	return -4, true, -4
}

func r_hes(fail bool) (int8, error, string) {
	if fail {
		return 0, errX, ""
	}
	return -4, nil, "s"
}

func r_hesc(fail bool) (int8, error, string) {
	if _, err := src(fail); err != nil {
		return 0, errX, ""
	}
	return -4, nil, "s"
}

func r_hef(fail bool) (int8, error, float64) {
	if fail {
		return 0, errX, 0
	}
	return -4, nil, 1.5
}

func r_hefc(fail bool) (int8, error, float64) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return -4, nil, 1.5
}

func r_heg(fail bool) (int8, error, float32) {
	if fail {
		return 0, errX, 0
	}
	return -4, nil, 2.5
}

func r_hegc(fail bool) (int8, error, float32) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return -4, nil, 2.5
}

func r_hei(fail bool) (int8, error, int) {
	if fail {
		return 0, errX, 0
	}
	return -4, nil, 3
}

func r_heic(fail bool) (int8, error, int) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return -4, nil, 3
}

func r_heb(fail bool) (int8, error, bool) {
	if fail {
		return 0, errX, false
	}
	return -4, nil, true
}

func r_hebc(fail bool) (int8, error, bool) {
	if _, err := src(fail); err != nil {
		return 0, errX, false
	}
	return -4, nil, true
}

func r_hee(fail bool) (int8, error, error) {
	if fail {
		return 0, errX, errX
	}
	return -4, nil, nil
}

func r_heec(fail bool) (int8, error, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, errX
	}
	return -4, nil, nil
}

func r_heh(fail bool) (int8, error, int8) {
	if fail {
		return 0, errX, 0
	}
	return -4, nil, -4
}

func r_hehc(fail bool) (int8, error, int8) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0
	}
	return -4, nil, -4
}

func r_hhs(fail bool) (int8, int8, string) {
	if fail {
		return 0, 0, ""
	}
	return -4, -4, "s"
}

func r_hhsc(fail bool) (int8, int8, string) {
	if _, err := src(fail); err != nil {
		return 0, 0, ""
	}
	return -4, -4, "s"
}

func r_hhf(fail bool) (int8, int8, float64) {
	if fail {
		return 0, 0, 0
	}
	return -4, -4, 1.5
}

func r_hhfc(fail bool) (int8, int8, float64) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, -4, 1.5
}

func r_hhg(fail bool) (int8, int8, float32) {
	if fail {
		return 0, 0, 0
	}
	return -4, -4, 2.5
}

func r_hhgc(fail bool) (int8, int8, float32) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, -4, 2.5
}

func r_hhi(fail bool) (int8, int8, int) {
	if fail {
		return 0, 0, 0
	}
	return -4, -4, 3
}

func r_hhic(fail bool) (int8, int8, int) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, -4, 3
}

func r_hhb(fail bool) (int8, int8, bool) {
	if fail {
		return 0, 0, false
	}
	return -4, -4, true
}

func r_hhbc(fail bool) (int8, int8, bool) {
	if _, err := src(fail); err != nil {
		return 0, 0, false
	}
	return -4, -4, true
}

func r_hhe(fail bool) (int8, int8, error) {
	if fail {
		return 0, 0, errX
	}
	return -4, -4, nil
}

func r_hhec(fail bool) (int8, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX
	}
	return -4, -4, nil
}

func r_hhh(fail bool) (int8, int8, int8) {
	if fail {
		return 0, 0, 0
	}
	return -4, -4, -4
}

func r_hhhc(fail bool) (int8, int8, int8) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0
	}
	return -4, -4, -4
}

func r_ssfe(fail bool) (string, string, float64, error) {
	if fail {
		return "", "", 0, errX
	}
	return "s", "s", 1.5, nil
}

func r_ssfec(fail bool) (string, string, float64, error) {
	if _, err := src(fail); err != nil {
		return "", "", 0, errX
	}
	return "s", "s", 1.5, nil
}

func r_ssge(fail bool) (string, string, float32, error) {
	if fail {
		return "", "", 0, errX
	}
	return "s", "s", 2.5, nil
}

func r_ssgec(fail bool) (string, string, float32, error) {
	if _, err := src(fail); err != nil {
		return "", "", 0, errX
	}
	return "s", "s", 2.5, nil
}

func r_sfse(fail bool) (string, float64, string, error) {
	if fail {
		return "", 0, "", errX
	}
	return "s", 1.5, "s", nil
}

func r_sfsec(fail bool) (string, float64, string, error) {
	if _, err := src(fail); err != nil {
		return "", 0, "", errX
	}
	return "s", 1.5, "s", nil
}

func r_sffe(fail bool) (string, float64, float64, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 1.5, 1.5, nil
}

func r_sffec(fail bool) (string, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 1.5, 1.5, nil
}

func r_sfge(fail bool) (string, float64, float32, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 1.5, 2.5, nil
}

func r_sfgec(fail bool) (string, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 1.5, 2.5, nil
}

func r_sfie(fail bool) (string, float64, int, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 1.5, 3, nil
}

func r_sfiec(fail bool) (string, float64, int, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 1.5, 3, nil
}

func r_sfbe(fail bool) (string, float64, bool, error) {
	if fail {
		return "", 0, false, errX
	}
	return "s", 1.5, true, nil
}

func r_sfbec(fail bool) (string, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return "", 0, false, errX
	}
	return "s", 1.5, true, nil
}

func r_sfee(fail bool) (string, float64, error, error) {
	if fail {
		return "", 0, errX, errX
	}
	return "s", 1.5, nil, nil
}

func r_sfeec(fail bool) (string, float64, error, error) {
	if _, err := src(fail); err != nil {
		return "", 0, errX, errX
	}
	return "s", 1.5, nil, nil
}

func r_sfhe(fail bool) (string, float64, int8, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 1.5, -4, nil
}

func r_sfhec(fail bool) (string, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 1.5, -4, nil
}

func r_sgse(fail bool) (string, float32, string, error) {
	if fail {
		return "", 0, "", errX
	}
	return "s", 2.5, "s", nil
}

func r_sgsec(fail bool) (string, float32, string, error) {
	if _, err := src(fail); err != nil {
		return "", 0, "", errX
	}
	return "s", 2.5, "s", nil
}

func r_sgfe(fail bool) (string, float32, float64, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 2.5, 1.5, nil
}

func r_sgfec(fail bool) (string, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 2.5, 1.5, nil
}

func r_sgge(fail bool) (string, float32, float32, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 2.5, 2.5, nil
}

func r_sggec(fail bool) (string, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 2.5, 2.5, nil
}

func r_sgie(fail bool) (string, float32, int, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 2.5, 3, nil
}

func r_sgiec(fail bool) (string, float32, int, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 2.5, 3, nil
}

func r_sgbe(fail bool) (string, float32, bool, error) {
	if fail {
		return "", 0, false, errX
	}
	return "s", 2.5, true, nil
}

func r_sgbec(fail bool) (string, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return "", 0, false, errX
	}
	return "s", 2.5, true, nil
}

func r_sgee(fail bool) (string, float32, error, error) {
	if fail {
		return "", 0, errX, errX
	}
	return "s", 2.5, nil, nil
}

func r_sgeec(fail bool) (string, float32, error, error) {
	if _, err := src(fail); err != nil {
		return "", 0, errX, errX
	}
	return "s", 2.5, nil, nil
}

func r_sghe(fail bool) (string, float32, int8, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 2.5, -4, nil
}

func r_sghec(fail bool) (string, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 2.5, -4, nil
}

func r_sife(fail bool) (string, int, float64, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 3, 1.5, nil
}

func r_sifec(fail bool) (string, int, float64, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 3, 1.5, nil
}

func r_sige(fail bool) (string, int, float32, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", 3, 2.5, nil
}

func r_sigec(fail bool) (string, int, float32, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", 3, 2.5, nil
}

func r_sbfe(fail bool) (string, bool, float64, error) {
	if fail {
		return "", false, 0, errX
	}
	return "s", true, 1.5, nil
}

func r_sbfec(fail bool) (string, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return "", false, 0, errX
	}
	return "s", true, 1.5, nil
}

func r_sbge(fail bool) (string, bool, float32, error) {
	if fail {
		return "", false, 0, errX
	}
	return "s", true, 2.5, nil
}

func r_sbgec(fail bool) (string, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return "", false, 0, errX
	}
	return "s", true, 2.5, nil
}

func r_sefe(fail bool) (string, error, float64, error) {
	if fail {
		return "", errX, 0, errX
	}
	return "s", nil, 1.5, nil
}

func r_sefec(fail bool) (string, error, float64, error) {
	if _, err := src(fail); err != nil {
		return "", errX, 0, errX
	}
	return "s", nil, 1.5, nil
}

func r_sege(fail bool) (string, error, float32, error) {
	if fail {
		return "", errX, 0, errX
	}
	return "s", nil, 2.5, nil
}

func r_segec(fail bool) (string, error, float32, error) {
	if _, err := src(fail); err != nil {
		return "", errX, 0, errX
	}
	return "s", nil, 2.5, nil
}

func r_shfe(fail bool) (string, int8, float64, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", -4, 1.5, nil
}

func r_shfec(fail bool) (string, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", -4, 1.5, nil
}

func r_shge(fail bool) (string, int8, float32, error) {
	if fail {
		return "", 0, 0, errX
	}
	return "s", -4, 2.5, nil
}

func r_shgec(fail bool) (string, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return "", 0, 0, errX
	}
	return "s", -4, 2.5, nil
}

func r_fsse(fail bool) (float64, string, string, error) {
	if fail {
		return 0, "", "", errX
	}
	return 1.5, "s", "s", nil
}

func r_fssec(fail bool) (float64, string, string, error) {
	if _, err := src(fail); err != nil {
		return 0, "", "", errX
	}
	return 1.5, "s", "s", nil
}

func r_fsfe(fail bool) (float64, string, float64, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 1.5, "s", 1.5, nil
}

func r_fsfec(fail bool) (float64, string, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 1.5, "s", 1.5, nil
}

func r_fsge(fail bool) (float64, string, float32, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 1.5, "s", 2.5, nil
}

func r_fsgec(fail bool) (float64, string, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 1.5, "s", 2.5, nil
}

func r_fsie(fail bool) (float64, string, int, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 1.5, "s", 3, nil
}

func r_fsiec(fail bool) (float64, string, int, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 1.5, "s", 3, nil
}

func r_fsbe(fail bool) (float64, string, bool, error) {
	if fail {
		return 0, "", false, errX
	}
	return 1.5, "s", true, nil
}

func r_fsbec(fail bool) (float64, string, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, "", false, errX
	}
	return 1.5, "s", true, nil
}

func r_fsee(fail bool) (float64, string, error, error) {
	if fail {
		return 0, "", errX, errX
	}
	return 1.5, "s", nil, nil
}

func r_fseec(fail bool) (float64, string, error, error) {
	if _, err := src(fail); err != nil {
		return 0, "", errX, errX
	}
	return 1.5, "s", nil, nil
}

func r_fshe(fail bool) (float64, string, int8, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 1.5, "s", -4, nil
}

func r_fshec(fail bool) (float64, string, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 1.5, "s", -4, nil
}

func r_ffse(fail bool) (float64, float64, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 1.5, 1.5, "s", nil
}

func r_ffsec(fail bool) (float64, float64, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 1.5, 1.5, "s", nil
}

func r_fffe(fail bool) (float64, float64, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, 1.5, nil
}

func r_fffec(fail bool) (float64, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, 1.5, nil
}

func r_ffge(fail bool) (float64, float64, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, 2.5, nil
}

func r_ffgec(fail bool) (float64, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, 2.5, nil
}

func r_ffie(fail bool) (float64, float64, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, 3, nil
}

func r_ffiec(fail bool) (float64, float64, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, 3, nil
}

func r_ffbe(fail bool) (float64, float64, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 1.5, 1.5, true, nil
}

func r_ffbec(fail bool) (float64, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 1.5, 1.5, true, nil
}

func r_ffee(fail bool) (float64, float64, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 1.5, 1.5, nil, nil
}

func r_ffeec(fail bool) (float64, float64, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 1.5, 1.5, nil, nil
}

func r_ffhe(fail bool) (float64, float64, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, -4, nil
}

func r_ffhec(fail bool) (float64, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 1.5, -4, nil
}

func r_fgse(fail bool) (float64, float32, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 1.5, 2.5, "s", nil
}

func r_fgsec(fail bool) (float64, float32, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 1.5, 2.5, "s", nil
}

func r_fgfe(fail bool) (float64, float32, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, 1.5, nil
}

func r_fgfec(fail bool) (float64, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, 1.5, nil
}

func r_fgge(fail bool) (float64, float32, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, 2.5, nil
}

func r_fggec(fail bool) (float64, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, 2.5, nil
}

func r_fgie(fail bool) (float64, float32, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, 3, nil
}

func r_fgiec(fail bool) (float64, float32, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, 3, nil
}

func r_fgbe(fail bool) (float64, float32, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 1.5, 2.5, true, nil
}

func r_fgbec(fail bool) (float64, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 1.5, 2.5, true, nil
}

func r_fgee(fail bool) (float64, float32, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 1.5, 2.5, nil, nil
}

func r_fgeec(fail bool) (float64, float32, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 1.5, 2.5, nil, nil
}

func r_fghe(fail bool) (float64, float32, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, -4, nil
}

func r_fghec(fail bool) (float64, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 2.5, -4, nil
}

func r_fise(fail bool) (float64, int, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 1.5, 3, "s", nil
}

func r_fisec(fail bool) (float64, int, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 1.5, 3, "s", nil
}

func r_fife(fail bool) (float64, int, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 3, 1.5, nil
}

func r_fifec(fail bool) (float64, int, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 3, 1.5, nil
}

func r_fige(fail bool) (float64, int, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 3, 2.5, nil
}

func r_figec(fail bool) (float64, int, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 3, 2.5, nil
}

func r_fiie(fail bool) (float64, int, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 3, 3, nil
}

func r_fiiec(fail bool) (float64, int, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 3, 3, nil
}

func r_fibe(fail bool) (float64, int, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 1.5, 3, true, nil
}

func r_fibec(fail bool) (float64, int, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 1.5, 3, true, nil
}

func r_fiee(fail bool) (float64, int, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 1.5, 3, nil, nil
}

func r_fieec(fail bool) (float64, int, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 1.5, 3, nil, nil
}

func r_fihe(fail bool) (float64, int, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, 3, -4, nil
}

func r_fihec(fail bool) (float64, int, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, 3, -4, nil
}

func r_fbse(fail bool) (float64, bool, string, error) {
	if fail {
		return 0, false, "", errX
	}
	return 1.5, true, "s", nil
}

func r_fbsec(fail bool) (float64, bool, string, error) {
	if _, err := src(fail); err != nil {
		return 0, false, "", errX
	}
	return 1.5, true, "s", nil
}

func r_fbfe(fail bool) (float64, bool, float64, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 1.5, true, 1.5, nil
}

func r_fbfec(fail bool) (float64, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 1.5, true, 1.5, nil
}

func r_fbge(fail bool) (float64, bool, float32, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 1.5, true, 2.5, nil
}

func r_fbgec(fail bool) (float64, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 1.5, true, 2.5, nil
}

func r_fbie(fail bool) (float64, bool, int, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 1.5, true, 3, nil
}

func r_fbiec(fail bool) (float64, bool, int, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 1.5, true, 3, nil
}

func r_fbbe(fail bool) (float64, bool, bool, error) {
	if fail {
		return 0, false, false, errX
	}
	return 1.5, true, true, nil
}

func r_fbbec(fail bool) (float64, bool, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, false, false, errX
	}
	return 1.5, true, true, nil
}

func r_fbee(fail bool) (float64, bool, error, error) {
	if fail {
		return 0, false, errX, errX
	}
	return 1.5, true, nil, nil
}

func r_fbeec(fail bool) (float64, bool, error, error) {
	if _, err := src(fail); err != nil {
		return 0, false, errX, errX
	}
	return 1.5, true, nil, nil
}

func r_fbhe(fail bool) (float64, bool, int8, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 1.5, true, -4, nil
}

func r_fbhec(fail bool) (float64, bool, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 1.5, true, -4, nil
}

func r_fese(fail bool) (float64, error, string, error) {
	if fail {
		return 0, errX, "", errX
	}
	return 1.5, nil, "s", nil
}

func r_fesec(fail bool) (float64, error, string, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, "", errX
	}
	return 1.5, nil, "s", nil
}

func r_fefe(fail bool) (float64, error, float64, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 1.5, nil, 1.5, nil
}

func r_fefec(fail bool) (float64, error, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 1.5, nil, 1.5, nil
}

func r_fege(fail bool) (float64, error, float32, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 1.5, nil, 2.5, nil
}

func r_fegec(fail bool) (float64, error, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 1.5, nil, 2.5, nil
}

func r_feie(fail bool) (float64, error, int, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 1.5, nil, 3, nil
}

func r_feiec(fail bool) (float64, error, int, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 1.5, nil, 3, nil
}

func r_febe(fail bool) (float64, error, bool, error) {
	if fail {
		return 0, errX, false, errX
	}
	return 1.5, nil, true, nil
}

func r_febec(fail bool) (float64, error, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, false, errX
	}
	return 1.5, nil, true, nil
}

func r_feee(fail bool) (float64, error, error, error) {
	if fail {
		return 0, errX, errX, errX
	}
	return 1.5, nil, nil, nil
}

func r_feeec(fail bool) (float64, error, error, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, errX, errX
	}
	return 1.5, nil, nil, nil
}

func r_fehe(fail bool) (float64, error, int8, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 1.5, nil, -4, nil
}

func r_fehec(fail bool) (float64, error, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 1.5, nil, -4, nil
}

func r_fhse(fail bool) (float64, int8, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 1.5, -4, "s", nil
}

func r_fhsec(fail bool) (float64, int8, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 1.5, -4, "s", nil
}

func r_fhfe(fail bool) (float64, int8, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, -4, 1.5, nil
}

func r_fhfec(fail bool) (float64, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, -4, 1.5, nil
}

func r_fhge(fail bool) (float64, int8, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, -4, 2.5, nil
}

func r_fhgec(fail bool) (float64, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, -4, 2.5, nil
}

func r_fhie(fail bool) (float64, int8, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, -4, 3, nil
}

func r_fhiec(fail bool) (float64, int8, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, -4, 3, nil
}

func r_fhbe(fail bool) (float64, int8, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 1.5, -4, true, nil
}

func r_fhbec(fail bool) (float64, int8, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 1.5, -4, true, nil
}

func r_fhee(fail bool) (float64, int8, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 1.5, -4, nil, nil
}

func r_fheec(fail bool) (float64, int8, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 1.5, -4, nil, nil
}

func r_fhhe(fail bool) (float64, int8, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 1.5, -4, -4, nil
}

func r_fhhec(fail bool) (float64, int8, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 1.5, -4, -4, nil
}

func r_gsse(fail bool) (float32, string, string, error) {
	if fail {
		return 0, "", "", errX
	}
	return 2.5, "s", "s", nil
}

func r_gssec(fail bool) (float32, string, string, error) {
	if _, err := src(fail); err != nil {
		return 0, "", "", errX
	}
	return 2.5, "s", "s", nil
}

func r_gsfe(fail bool) (float32, string, float64, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 2.5, "s", 1.5, nil
}

func r_gsfec(fail bool) (float32, string, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 2.5, "s", 1.5, nil
}

func r_gsge(fail bool) (float32, string, float32, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 2.5, "s", 2.5, nil
}

func r_gsgec(fail bool) (float32, string, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 2.5, "s", 2.5, nil
}

func r_gsie(fail bool) (float32, string, int, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 2.5, "s", 3, nil
}

func r_gsiec(fail bool) (float32, string, int, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 2.5, "s", 3, nil
}

func r_gsbe(fail bool) (float32, string, bool, error) {
	if fail {
		return 0, "", false, errX
	}
	return 2.5, "s", true, nil
}

func r_gsbec(fail bool) (float32, string, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, "", false, errX
	}
	return 2.5, "s", true, nil
}

func r_gsee(fail bool) (float32, string, error, error) {
	if fail {
		return 0, "", errX, errX
	}
	return 2.5, "s", nil, nil
}

func r_gseec(fail bool) (float32, string, error, error) {
	if _, err := src(fail); err != nil {
		return 0, "", errX, errX
	}
	return 2.5, "s", nil, nil
}

func r_gshe(fail bool) (float32, string, int8, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 2.5, "s", -4, nil
}

func r_gshec(fail bool) (float32, string, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 2.5, "s", -4, nil
}

func r_gfse(fail bool) (float32, float64, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 2.5, 1.5, "s", nil
}

func r_gfsec(fail bool) (float32, float64, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 2.5, 1.5, "s", nil
}

func r_gffe(fail bool) (float32, float64, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, 1.5, nil
}

func r_gffec(fail bool) (float32, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, 1.5, nil
}

func r_gfge(fail bool) (float32, float64, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, 2.5, nil
}

func r_gfgec(fail bool) (float32, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, 2.5, nil
}

func r_gfie(fail bool) (float32, float64, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, 3, nil
}

func r_gfiec(fail bool) (float32, float64, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, 3, nil
}

func r_gfbe(fail bool) (float32, float64, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 2.5, 1.5, true, nil
}

func r_gfbec(fail bool) (float32, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 2.5, 1.5, true, nil
}

func r_gfee(fail bool) (float32, float64, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 2.5, 1.5, nil, nil
}

func r_gfeec(fail bool) (float32, float64, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 2.5, 1.5, nil, nil
}

func r_gfhe(fail bool) (float32, float64, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, -4, nil
}

func r_gfhec(fail bool) (float32, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 1.5, -4, nil
}

func r_ggse(fail bool) (float32, float32, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 2.5, 2.5, "s", nil
}

func r_ggsec(fail bool) (float32, float32, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 2.5, 2.5, "s", nil
}

func r_ggfe(fail bool) (float32, float32, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, 1.5, nil
}

func r_ggfec(fail bool) (float32, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, 1.5, nil
}

func r_ggge(fail bool) (float32, float32, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, 2.5, nil
}

func r_gggec(fail bool) (float32, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, 2.5, nil
}

func r_ggie(fail bool) (float32, float32, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, 3, nil
}

func r_ggiec(fail bool) (float32, float32, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, 3, nil
}

func r_ggbe(fail bool) (float32, float32, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 2.5, 2.5, true, nil
}

func r_ggbec(fail bool) (float32, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 2.5, 2.5, true, nil
}

func r_ggee(fail bool) (float32, float32, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 2.5, 2.5, nil, nil
}

func r_ggeec(fail bool) (float32, float32, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 2.5, 2.5, nil, nil
}

func r_gghe(fail bool) (float32, float32, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, -4, nil
}

func r_gghec(fail bool) (float32, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 2.5, -4, nil
}

func r_gise(fail bool) (float32, int, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 2.5, 3, "s", nil
}

func r_gisec(fail bool) (float32, int, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 2.5, 3, "s", nil
}

func r_gife(fail bool) (float32, int, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 3, 1.5, nil
}

func r_gifec(fail bool) (float32, int, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 3, 1.5, nil
}

func r_gige(fail bool) (float32, int, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 3, 2.5, nil
}

func r_gigec(fail bool) (float32, int, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 3, 2.5, nil
}

func r_giie(fail bool) (float32, int, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 3, 3, nil
}

func r_giiec(fail bool) (float32, int, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 3, 3, nil
}

func r_gibe(fail bool) (float32, int, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 2.5, 3, true, nil
}

func r_gibec(fail bool) (float32, int, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 2.5, 3, true, nil
}

func r_giee(fail bool) (float32, int, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 2.5, 3, nil, nil
}

func r_gieec(fail bool) (float32, int, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 2.5, 3, nil, nil
}

func r_gihe(fail bool) (float32, int, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, 3, -4, nil
}

func r_gihec(fail bool) (float32, int, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, 3, -4, nil
}

func r_gbse(fail bool) (float32, bool, string, error) {
	if fail {
		return 0, false, "", errX
	}
	return 2.5, true, "s", nil
}

func r_gbsec(fail bool) (float32, bool, string, error) {
	if _, err := src(fail); err != nil {
		return 0, false, "", errX
	}
	return 2.5, true, "s", nil
}

func r_gbfe(fail bool) (float32, bool, float64, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 2.5, true, 1.5, nil
}

func r_gbfec(fail bool) (float32, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 2.5, true, 1.5, nil
}

func r_gbge(fail bool) (float32, bool, float32, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 2.5, true, 2.5, nil
}

func r_gbgec(fail bool) (float32, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 2.5, true, 2.5, nil
}

func r_gbie(fail bool) (float32, bool, int, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 2.5, true, 3, nil
}

func r_gbiec(fail bool) (float32, bool, int, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 2.5, true, 3, nil
}

func r_gbbe(fail bool) (float32, bool, bool, error) {
	if fail {
		return 0, false, false, errX
	}
	return 2.5, true, true, nil
}

func r_gbbec(fail bool) (float32, bool, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, false, false, errX
	}
	return 2.5, true, true, nil
}

func r_gbee(fail bool) (float32, bool, error, error) {
	if fail {
		return 0, false, errX, errX
	}
	return 2.5, true, nil, nil
}

func r_gbeec(fail bool) (float32, bool, error, error) {
	if _, err := src(fail); err != nil {
		return 0, false, errX, errX
	}
	return 2.5, true, nil, nil
}

func r_gbhe(fail bool) (float32, bool, int8, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 2.5, true, -4, nil
}

func r_gbhec(fail bool) (float32, bool, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 2.5, true, -4, nil
}

func r_gese(fail bool) (float32, error, string, error) {
	if fail {
		return 0, errX, "", errX
	}
	return 2.5, nil, "s", nil
}

func r_gesec(fail bool) (float32, error, string, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, "", errX
	}
	return 2.5, nil, "s", nil
}

func r_gefe(fail bool) (float32, error, float64, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 2.5, nil, 1.5, nil
}

func r_gefec(fail bool) (float32, error, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 2.5, nil, 1.5, nil
}

func r_gege(fail bool) (float32, error, float32, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 2.5, nil, 2.5, nil
}

func r_gegec(fail bool) (float32, error, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 2.5, nil, 2.5, nil
}

func r_geie(fail bool) (float32, error, int, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 2.5, nil, 3, nil
}

func r_geiec(fail bool) (float32, error, int, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 2.5, nil, 3, nil
}

func r_gebe(fail bool) (float32, error, bool, error) {
	if fail {
		return 0, errX, false, errX
	}
	return 2.5, nil, true, nil
}

func r_gebec(fail bool) (float32, error, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, false, errX
	}
	return 2.5, nil, true, nil
}

func r_geee(fail bool) (float32, error, error, error) {
	if fail {
		return 0, errX, errX, errX
	}
	return 2.5, nil, nil, nil
}

func r_geeec(fail bool) (float32, error, error, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, errX, errX
	}
	return 2.5, nil, nil, nil
}

func r_gehe(fail bool) (float32, error, int8, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 2.5, nil, -4, nil
}

func r_gehec(fail bool) (float32, error, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 2.5, nil, -4, nil
}

func r_ghse(fail bool) (float32, int8, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 2.5, -4, "s", nil
}

func r_ghsec(fail bool) (float32, int8, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 2.5, -4, "s", nil
}

func r_ghfe(fail bool) (float32, int8, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, -4, 1.5, nil
}

func r_ghfec(fail bool) (float32, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, -4, 1.5, nil
}

func r_ghge(fail bool) (float32, int8, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, -4, 2.5, nil
}

func r_ghgec(fail bool) (float32, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, -4, 2.5, nil
}

func r_ghie(fail bool) (float32, int8, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, -4, 3, nil
}

func r_ghiec(fail bool) (float32, int8, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, -4, 3, nil
}

func r_ghbe(fail bool) (float32, int8, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 2.5, -4, true, nil
}

func r_ghbec(fail bool) (float32, int8, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 2.5, -4, true, nil
}

func r_ghee(fail bool) (float32, int8, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 2.5, -4, nil, nil
}

func r_gheec(fail bool) (float32, int8, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 2.5, -4, nil, nil
}

func r_ghhe(fail bool) (float32, int8, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 2.5, -4, -4, nil
}

func r_ghhec(fail bool) (float32, int8, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 2.5, -4, -4, nil
}

func r_isfe(fail bool) (int, string, float64, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 3, "s", 1.5, nil
}

func r_isfec(fail bool) (int, string, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 3, "s", 1.5, nil
}

func r_isge(fail bool) (int, string, float32, error) {
	if fail {
		return 0, "", 0, errX
	}
	return 3, "s", 2.5, nil
}

func r_isgec(fail bool) (int, string, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return 3, "s", 2.5, nil
}

func r_ifse(fail bool) (int, float64, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 3, 1.5, "s", nil
}

func r_ifsec(fail bool) (int, float64, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 3, 1.5, "s", nil
}

func r_iffe(fail bool) (int, float64, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 1.5, 1.5, nil
}

func r_iffec(fail bool) (int, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 1.5, 1.5, nil
}

func r_ifge(fail bool) (int, float64, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 1.5, 2.5, nil
}

func r_ifgec(fail bool) (int, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 1.5, 2.5, nil
}

func r_ifie(fail bool) (int, float64, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 1.5, 3, nil
}

func r_ifiec(fail bool) (int, float64, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 1.5, 3, nil
}

func r_ifbe(fail bool) (int, float64, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 3, 1.5, true, nil
}

func r_ifbec(fail bool) (int, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 3, 1.5, true, nil
}

func r_ifee(fail bool) (int, float64, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 3, 1.5, nil, nil
}

func r_ifeec(fail bool) (int, float64, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 3, 1.5, nil, nil
}

func r_ifhe(fail bool) (int, float64, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 1.5, -4, nil
}

func r_ifhec(fail bool) (int, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 1.5, -4, nil
}

func r_igse(fail bool) (int, float32, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return 3, 2.5, "s", nil
}

func r_igsec(fail bool) (int, float32, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return 3, 2.5, "s", nil
}

func r_igfe(fail bool) (int, float32, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 2.5, 1.5, nil
}

func r_igfec(fail bool) (int, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 2.5, 1.5, nil
}

func r_igge(fail bool) (int, float32, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 2.5, 2.5, nil
}

func r_iggec(fail bool) (int, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 2.5, 2.5, nil
}

func r_igie(fail bool) (int, float32, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 2.5, 3, nil
}

func r_igiec(fail bool) (int, float32, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 2.5, 3, nil
}

func r_igbe(fail bool) (int, float32, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return 3, 2.5, true, nil
}

func r_igbec(fail bool) (int, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return 3, 2.5, true, nil
}

func r_igee(fail bool) (int, float32, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return 3, 2.5, nil, nil
}

func r_igeec(fail bool) (int, float32, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return 3, 2.5, nil, nil
}

func r_ighe(fail bool) (int, float32, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 2.5, -4, nil
}

func r_ighec(fail bool) (int, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 2.5, -4, nil
}

func r_iife(fail bool) (int, int, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 3, 1.5, nil
}

func r_iifec(fail bool) (int, int, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 3, 1.5, nil
}

func r_iige(fail bool) (int, int, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, 3, 2.5, nil
}

func r_iigec(fail bool) (int, int, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, 3, 2.5, nil
}

func r_ibfe(fail bool) (int, bool, float64, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 3, true, 1.5, nil
}

func r_ibfec(fail bool) (int, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 3, true, 1.5, nil
}

func r_ibge(fail bool) (int, bool, float32, error) {
	if fail {
		return 0, false, 0, errX
	}
	return 3, true, 2.5, nil
}

func r_ibgec(fail bool) (int, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return 3, true, 2.5, nil
}

func r_iefe(fail bool) (int, error, float64, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 3, nil, 1.5, nil
}

func r_iefec(fail bool) (int, error, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 3, nil, 1.5, nil
}

func r_iege(fail bool) (int, error, float32, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return 3, nil, 2.5, nil
}

func r_iegec(fail bool) (int, error, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return 3, nil, 2.5, nil
}

func r_ihfe(fail bool) (int, int8, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, -4, 1.5, nil
}

func r_ihfec(fail bool) (int, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, -4, 1.5, nil
}

func r_ihge(fail bool) (int, int8, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return 3, -4, 2.5, nil
}

func r_ihgec(fail bool) (int, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return 3, -4, 2.5, nil
}

func r_bsfe(fail bool) (bool, string, float64, error) {
	if fail {
		return false, "", 0, errX
	}
	return true, "s", 1.5, nil
}

func r_bsfec(fail bool) (bool, string, float64, error) {
	if _, err := src(fail); err != nil {
		return false, "", 0, errX
	}
	return true, "s", 1.5, nil
}

func r_bsge(fail bool) (bool, string, float32, error) {
	if fail {
		return false, "", 0, errX
	}
	return true, "s", 2.5, nil
}

func r_bsgec(fail bool) (bool, string, float32, error) {
	if _, err := src(fail); err != nil {
		return false, "", 0, errX
	}
	return true, "s", 2.5, nil
}

func r_bfse(fail bool) (bool, float64, string, error) {
	if fail {
		return false, 0, "", errX
	}
	return true, 1.5, "s", nil
}

func r_bfsec(fail bool) (bool, float64, string, error) {
	if _, err := src(fail); err != nil {
		return false, 0, "", errX
	}
	return true, 1.5, "s", nil
}

func r_bffe(fail bool) (bool, float64, float64, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 1.5, 1.5, nil
}

func r_bffec(fail bool) (bool, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 1.5, 1.5, nil
}

func r_bfge(fail bool) (bool, float64, float32, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 1.5, 2.5, nil
}

func r_bfgec(fail bool) (bool, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 1.5, 2.5, nil
}

func r_bfie(fail bool) (bool, float64, int, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 1.5, 3, nil
}

func r_bfiec(fail bool) (bool, float64, int, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 1.5, 3, nil
}

func r_bfbe(fail bool) (bool, float64, bool, error) {
	if fail {
		return false, 0, false, errX
	}
	return true, 1.5, true, nil
}

func r_bfbec(fail bool) (bool, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return false, 0, false, errX
	}
	return true, 1.5, true, nil
}

func r_bfee(fail bool) (bool, float64, error, error) {
	if fail {
		return false, 0, errX, errX
	}
	return true, 1.5, nil, nil
}

func r_bfeec(fail bool) (bool, float64, error, error) {
	if _, err := src(fail); err != nil {
		return false, 0, errX, errX
	}
	return true, 1.5, nil, nil
}

func r_bfhe(fail bool) (bool, float64, int8, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 1.5, -4, nil
}

func r_bfhec(fail bool) (bool, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 1.5, -4, nil
}

func r_bgse(fail bool) (bool, float32, string, error) {
	if fail {
		return false, 0, "", errX
	}
	return true, 2.5, "s", nil
}

func r_bgsec(fail bool) (bool, float32, string, error) {
	if _, err := src(fail); err != nil {
		return false, 0, "", errX
	}
	return true, 2.5, "s", nil
}

func r_bgfe(fail bool) (bool, float32, float64, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 2.5, 1.5, nil
}

func r_bgfec(fail bool) (bool, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 2.5, 1.5, nil
}

func r_bgge(fail bool) (bool, float32, float32, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 2.5, 2.5, nil
}

func r_bggec(fail bool) (bool, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 2.5, 2.5, nil
}

func r_bgie(fail bool) (bool, float32, int, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 2.5, 3, nil
}

func r_bgiec(fail bool) (bool, float32, int, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 2.5, 3, nil
}

func r_bgbe(fail bool) (bool, float32, bool, error) {
	if fail {
		return false, 0, false, errX
	}
	return true, 2.5, true, nil
}

func r_bgbec(fail bool) (bool, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return false, 0, false, errX
	}
	return true, 2.5, true, nil
}

func r_bgee(fail bool) (bool, float32, error, error) {
	if fail {
		return false, 0, errX, errX
	}
	return true, 2.5, nil, nil
}

func r_bgeec(fail bool) (bool, float32, error, error) {
	if _, err := src(fail); err != nil {
		return false, 0, errX, errX
	}
	return true, 2.5, nil, nil
}

func r_bghe(fail bool) (bool, float32, int8, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 2.5, -4, nil
}

func r_bghec(fail bool) (bool, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 2.5, -4, nil
}

func r_bife(fail bool) (bool, int, float64, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 3, 1.5, nil
}

func r_bifec(fail bool) (bool, int, float64, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 3, 1.5, nil
}

func r_bige(fail bool) (bool, int, float32, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, 3, 2.5, nil
}

func r_bigec(fail bool) (bool, int, float32, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, 3, 2.5, nil
}

func r_bbfe(fail bool) (bool, bool, float64, error) {
	if fail {
		return false, false, 0, errX
	}
	return true, true, 1.5, nil
}

func r_bbfec(fail bool) (bool, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return false, false, 0, errX
	}
	return true, true, 1.5, nil
}

func r_bbge(fail bool) (bool, bool, float32, error) {
	if fail {
		return false, false, 0, errX
	}
	return true, true, 2.5, nil
}

func r_bbgec(fail bool) (bool, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return false, false, 0, errX
	}
	return true, true, 2.5, nil
}

func r_befe(fail bool) (bool, error, float64, error) {
	if fail {
		return false, errX, 0, errX
	}
	return true, nil, 1.5, nil
}

func r_befec(fail bool) (bool, error, float64, error) {
	if _, err := src(fail); err != nil {
		return false, errX, 0, errX
	}
	return true, nil, 1.5, nil
}

func r_bege(fail bool) (bool, error, float32, error) {
	if fail {
		return false, errX, 0, errX
	}
	return true, nil, 2.5, nil
}

func r_begec(fail bool) (bool, error, float32, error) {
	if _, err := src(fail); err != nil {
		return false, errX, 0, errX
	}
	return true, nil, 2.5, nil
}

func r_bhfe(fail bool) (bool, int8, float64, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, -4, 1.5, nil
}

func r_bhfec(fail bool) (bool, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, -4, 1.5, nil
}

func r_bhge(fail bool) (bool, int8, float32, error) {
	if fail {
		return false, 0, 0, errX
	}
	return true, -4, 2.5, nil
}

func r_bhgec(fail bool) (bool, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return false, 0, 0, errX
	}
	return true, -4, 2.5, nil
}

func r_esfe(fail bool) (error, string, float64, error) {
	if fail {
		return errX, "", 0, errX
	}
	return nil, "s", 1.5, nil
}

func r_esfec(fail bool) (error, string, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, "", 0, errX
	}
	return nil, "s", 1.5, nil
}

func r_esge(fail bool) (error, string, float32, error) {
	if fail {
		return errX, "", 0, errX
	}
	return nil, "s", 2.5, nil
}

func r_esgec(fail bool) (error, string, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, "", 0, errX
	}
	return nil, "s", 2.5, nil
}

func r_efse(fail bool) (error, float64, string, error) {
	if fail {
		return errX, 0, "", errX
	}
	return nil, 1.5, "s", nil
}

func r_efsec(fail bool) (error, float64, string, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, "", errX
	}
	return nil, 1.5, "s", nil
}

func r_effe(fail bool) (error, float64, float64, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 1.5, 1.5, nil
}

func r_effec(fail bool) (error, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 1.5, 1.5, nil
}

func r_efge(fail bool) (error, float64, float32, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 1.5, 2.5, nil
}

func r_efgec(fail bool) (error, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 1.5, 2.5, nil
}

func r_efie(fail bool) (error, float64, int, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 1.5, 3, nil
}

func r_efiec(fail bool) (error, float64, int, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 1.5, 3, nil
}

func r_efbe(fail bool) (error, float64, bool, error) {
	if fail {
		return errX, 0, false, errX
	}
	return nil, 1.5, true, nil
}

func r_efbec(fail bool) (error, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, false, errX
	}
	return nil, 1.5, true, nil
}

func r_efee(fail bool) (error, float64, error, error) {
	if fail {
		return errX, 0, errX, errX
	}
	return nil, 1.5, nil, nil
}

func r_efeec(fail bool) (error, float64, error, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, errX, errX
	}
	return nil, 1.5, nil, nil
}

func r_efhe(fail bool) (error, float64, int8, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 1.5, -4, nil
}

func r_efhec(fail bool) (error, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 1.5, -4, nil
}

func r_egse(fail bool) (error, float32, string, error) {
	if fail {
		return errX, 0, "", errX
	}
	return nil, 2.5, "s", nil
}

func r_egsec(fail bool) (error, float32, string, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, "", errX
	}
	return nil, 2.5, "s", nil
}

func r_egfe(fail bool) (error, float32, float64, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 2.5, 1.5, nil
}

func r_egfec(fail bool) (error, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 2.5, 1.5, nil
}

func r_egge(fail bool) (error, float32, float32, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 2.5, 2.5, nil
}

func r_eggec(fail bool) (error, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 2.5, 2.5, nil
}

func r_egie(fail bool) (error, float32, int, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 2.5, 3, nil
}

func r_egiec(fail bool) (error, float32, int, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 2.5, 3, nil
}

func r_egbe(fail bool) (error, float32, bool, error) {
	if fail {
		return errX, 0, false, errX
	}
	return nil, 2.5, true, nil
}

func r_egbec(fail bool) (error, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, false, errX
	}
	return nil, 2.5, true, nil
}

func r_egee(fail bool) (error, float32, error, error) {
	if fail {
		return errX, 0, errX, errX
	}
	return nil, 2.5, nil, nil
}

func r_egeec(fail bool) (error, float32, error, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, errX, errX
	}
	return nil, 2.5, nil, nil
}

func r_eghe(fail bool) (error, float32, int8, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 2.5, -4, nil
}

func r_eghec(fail bool) (error, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 2.5, -4, nil
}

func r_eife(fail bool) (error, int, float64, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 3, 1.5, nil
}

func r_eifec(fail bool) (error, int, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 3, 1.5, nil
}

func r_eige(fail bool) (error, int, float32, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, 3, 2.5, nil
}

func r_eigec(fail bool) (error, int, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, 3, 2.5, nil
}

func r_ebfe(fail bool) (error, bool, float64, error) {
	if fail {
		return errX, false, 0, errX
	}
	return nil, true, 1.5, nil
}

func r_ebfec(fail bool) (error, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, false, 0, errX
	}
	return nil, true, 1.5, nil
}

func r_ebge(fail bool) (error, bool, float32, error) {
	if fail {
		return errX, false, 0, errX
	}
	return nil, true, 2.5, nil
}

func r_ebgec(fail bool) (error, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, false, 0, errX
	}
	return nil, true, 2.5, nil
}

func r_eefe(fail bool) (error, error, float64, error) {
	if fail {
		return errX, errX, 0, errX
	}
	return nil, nil, 1.5, nil
}

func r_eefec(fail bool) (error, error, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, errX, 0, errX
	}
	return nil, nil, 1.5, nil
}

func r_eege(fail bool) (error, error, float32, error) {
	if fail {
		return errX, errX, 0, errX
	}
	return nil, nil, 2.5, nil
}

func r_eegec(fail bool) (error, error, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, errX, 0, errX
	}
	return nil, nil, 2.5, nil
}

func r_ehfe(fail bool) (error, int8, float64, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, -4, 1.5, nil
}

func r_ehfec(fail bool) (error, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, -4, 1.5, nil
}

func r_ehge(fail bool) (error, int8, float32, error) {
	if fail {
		return errX, 0, 0, errX
	}
	return nil, -4, 2.5, nil
}

func r_ehgec(fail bool) (error, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return errX, 0, 0, errX
	}
	return nil, -4, 2.5, nil
}

func r_hsfe(fail bool) (int8, string, float64, error) {
	if fail {
		return 0, "", 0, errX
	}
	return -4, "s", 1.5, nil
}

func r_hsfec(fail bool) (int8, string, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return -4, "s", 1.5, nil
}

func r_hsge(fail bool) (int8, string, float32, error) {
	if fail {
		return 0, "", 0, errX
	}
	return -4, "s", 2.5, nil
}

func r_hsgec(fail bool) (int8, string, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, "", 0, errX
	}
	return -4, "s", 2.5, nil
}

func r_hfse(fail bool) (int8, float64, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return -4, 1.5, "s", nil
}

func r_hfsec(fail bool) (int8, float64, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return -4, 1.5, "s", nil
}

func r_hffe(fail bool) (int8, float64, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 1.5, 1.5, nil
}

func r_hffec(fail bool) (int8, float64, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 1.5, 1.5, nil
}

func r_hfge(fail bool) (int8, float64, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 1.5, 2.5, nil
}

func r_hfgec(fail bool) (int8, float64, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 1.5, 2.5, nil
}

func r_hfie(fail bool) (int8, float64, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 1.5, 3, nil
}

func r_hfiec(fail bool) (int8, float64, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 1.5, 3, nil
}

func r_hfbe(fail bool) (int8, float64, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return -4, 1.5, true, nil
}

func r_hfbec(fail bool) (int8, float64, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return -4, 1.5, true, nil
}

func r_hfee(fail bool) (int8, float64, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return -4, 1.5, nil, nil
}

func r_hfeec(fail bool) (int8, float64, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return -4, 1.5, nil, nil
}

func r_hfhe(fail bool) (int8, float64, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 1.5, -4, nil
}

func r_hfhec(fail bool) (int8, float64, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 1.5, -4, nil
}

func r_hgse(fail bool) (int8, float32, string, error) {
	if fail {
		return 0, 0, "", errX
	}
	return -4, 2.5, "s", nil
}

func r_hgsec(fail bool) (int8, float32, string, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, "", errX
	}
	return -4, 2.5, "s", nil
}

func r_hgfe(fail bool) (int8, float32, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 2.5, 1.5, nil
}

func r_hgfec(fail bool) (int8, float32, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 2.5, 1.5, nil
}

func r_hgge(fail bool) (int8, float32, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 2.5, 2.5, nil
}

func r_hggec(fail bool) (int8, float32, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 2.5, 2.5, nil
}

func r_hgie(fail bool) (int8, float32, int, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 2.5, 3, nil
}

func r_hgiec(fail bool) (int8, float32, int, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 2.5, 3, nil
}

func r_hgbe(fail bool) (int8, float32, bool, error) {
	if fail {
		return 0, 0, false, errX
	}
	return -4, 2.5, true, nil
}

func r_hgbec(fail bool) (int8, float32, bool, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, false, errX
	}
	return -4, 2.5, true, nil
}

func r_hgee(fail bool) (int8, float32, error, error) {
	if fail {
		return 0, 0, errX, errX
	}
	return -4, 2.5, nil, nil
}

func r_hgeec(fail bool) (int8, float32, error, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, errX, errX
	}
	return -4, 2.5, nil, nil
}

func r_hghe(fail bool) (int8, float32, int8, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 2.5, -4, nil
}

func r_hghec(fail bool) (int8, float32, int8, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 2.5, -4, nil
}

func r_hife(fail bool) (int8, int, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 3, 1.5, nil
}

func r_hifec(fail bool) (int8, int, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 3, 1.5, nil
}

func r_hige(fail bool) (int8, int, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, 3, 2.5, nil
}

func r_higec(fail bool) (int8, int, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, 3, 2.5, nil
}

func r_hbfe(fail bool) (int8, bool, float64, error) {
	if fail {
		return 0, false, 0, errX
	}
	return -4, true, 1.5, nil
}

func r_hbfec(fail bool) (int8, bool, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return -4, true, 1.5, nil
}

func r_hbge(fail bool) (int8, bool, float32, error) {
	if fail {
		return 0, false, 0, errX
	}
	return -4, true, 2.5, nil
}

func r_hbgec(fail bool) (int8, bool, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, false, 0, errX
	}
	return -4, true, 2.5, nil
}

func r_hefe(fail bool) (int8, error, float64, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return -4, nil, 1.5, nil
}

func r_hefec(fail bool) (int8, error, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return -4, nil, 1.5, nil
}

func r_hege(fail bool) (int8, error, float32, error) {
	if fail {
		return 0, errX, 0, errX
	}
	return -4, nil, 2.5, nil
}

func r_hegec(fail bool) (int8, error, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, errX, 0, errX
	}
	return -4, nil, 2.5, nil
}

func r_hhfe(fail bool) (int8, int8, float64, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, -4, 1.5, nil
}

func r_hhfec(fail bool) (int8, int8, float64, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, -4, 1.5, nil
}

func r_hhge(fail bool) (int8, int8, float32, error) {
	if fail {
		return 0, 0, 0, errX
	}
	return -4, -4, 2.5, nil
}

func r_hhgec(fail bool) (int8, int8, float32, error) {
	if _, err := src(fail); err != nil {
		return 0, 0, 0, errX
	}
	return -4, -4, 2.5, nil
}

func main() {
	try("r_ss", func() { fmt.Println("r_ss", fmt.Sprint(r_ss(true)), fmt.Sprint(r_ss(false))) })
	try("r_ssc", func() { fmt.Println("r_ssc", fmt.Sprint(r_ssc(true)), fmt.Sprint(r_ssc(false))) })
	try("r_sf", func() { fmt.Println("r_sf", fmt.Sprint(r_sf(true)), fmt.Sprint(r_sf(false))) })
	try("r_sfc", func() { fmt.Println("r_sfc", fmt.Sprint(r_sfc(true)), fmt.Sprint(r_sfc(false))) })
	try("r_sg", func() { fmt.Println("r_sg", fmt.Sprint(r_sg(true)), fmt.Sprint(r_sg(false))) })
	try("r_sgc", func() { fmt.Println("r_sgc", fmt.Sprint(r_sgc(true)), fmt.Sprint(r_sgc(false))) })
	try("r_si", func() { fmt.Println("r_si", fmt.Sprint(r_si(true)), fmt.Sprint(r_si(false))) })
	try("r_sic", func() { fmt.Println("r_sic", fmt.Sprint(r_sic(true)), fmt.Sprint(r_sic(false))) })
	try("r_sb", func() { fmt.Println("r_sb", fmt.Sprint(r_sb(true)), fmt.Sprint(r_sb(false))) })
	try("r_sbc", func() { fmt.Println("r_sbc", fmt.Sprint(r_sbc(true)), fmt.Sprint(r_sbc(false))) })
	try("r_se", func() { fmt.Println("r_se", fmt.Sprint(r_se(true)), fmt.Sprint(r_se(false))) })
	try("r_sec", func() { fmt.Println("r_sec", fmt.Sprint(r_sec(true)), fmt.Sprint(r_sec(false))) })
	try("r_sh", func() { fmt.Println("r_sh", fmt.Sprint(r_sh(true)), fmt.Sprint(r_sh(false))) })
	try("r_shc", func() { fmt.Println("r_shc", fmt.Sprint(r_shc(true)), fmt.Sprint(r_shc(false))) })
	try("r_fs", func() { fmt.Println("r_fs", fmt.Sprint(r_fs(true)), fmt.Sprint(r_fs(false))) })
	try("r_fsc", func() { fmt.Println("r_fsc", fmt.Sprint(r_fsc(true)), fmt.Sprint(r_fsc(false))) })
	try("r_ff", func() { fmt.Println("r_ff", fmt.Sprint(r_ff(true)), fmt.Sprint(r_ff(false))) })
	try("r_ffc", func() { fmt.Println("r_ffc", fmt.Sprint(r_ffc(true)), fmt.Sprint(r_ffc(false))) })
	try("r_fg", func() { fmt.Println("r_fg", fmt.Sprint(r_fg(true)), fmt.Sprint(r_fg(false))) })
	try("r_fgc", func() { fmt.Println("r_fgc", fmt.Sprint(r_fgc(true)), fmt.Sprint(r_fgc(false))) })
	try("r_fi", func() { fmt.Println("r_fi", fmt.Sprint(r_fi(true)), fmt.Sprint(r_fi(false))) })
	try("r_fic", func() { fmt.Println("r_fic", fmt.Sprint(r_fic(true)), fmt.Sprint(r_fic(false))) })
	try("r_fb", func() { fmt.Println("r_fb", fmt.Sprint(r_fb(true)), fmt.Sprint(r_fb(false))) })
	try("r_fbc", func() { fmt.Println("r_fbc", fmt.Sprint(r_fbc(true)), fmt.Sprint(r_fbc(false))) })
	try("r_fe", func() { fmt.Println("r_fe", fmt.Sprint(r_fe(true)), fmt.Sprint(r_fe(false))) })
	try("r_fec", func() { fmt.Println("r_fec", fmt.Sprint(r_fec(true)), fmt.Sprint(r_fec(false))) })
	try("r_fh", func() { fmt.Println("r_fh", fmt.Sprint(r_fh(true)), fmt.Sprint(r_fh(false))) })
	try("r_fhc", func() { fmt.Println("r_fhc", fmt.Sprint(r_fhc(true)), fmt.Sprint(r_fhc(false))) })
	try("r_gs", func() { fmt.Println("r_gs", fmt.Sprint(r_gs(true)), fmt.Sprint(r_gs(false))) })
	try("r_gsc", func() { fmt.Println("r_gsc", fmt.Sprint(r_gsc(true)), fmt.Sprint(r_gsc(false))) })
	try("r_gf", func() { fmt.Println("r_gf", fmt.Sprint(r_gf(true)), fmt.Sprint(r_gf(false))) })
	try("r_gfc", func() { fmt.Println("r_gfc", fmt.Sprint(r_gfc(true)), fmt.Sprint(r_gfc(false))) })
	try("r_gg", func() { fmt.Println("r_gg", fmt.Sprint(r_gg(true)), fmt.Sprint(r_gg(false))) })
	try("r_ggc", func() { fmt.Println("r_ggc", fmt.Sprint(r_ggc(true)), fmt.Sprint(r_ggc(false))) })
	try("r_gi", func() { fmt.Println("r_gi", fmt.Sprint(r_gi(true)), fmt.Sprint(r_gi(false))) })
	try("r_gic", func() { fmt.Println("r_gic", fmt.Sprint(r_gic(true)), fmt.Sprint(r_gic(false))) })
	try("r_gb", func() { fmt.Println("r_gb", fmt.Sprint(r_gb(true)), fmt.Sprint(r_gb(false))) })
	try("r_gbc", func() { fmt.Println("r_gbc", fmt.Sprint(r_gbc(true)), fmt.Sprint(r_gbc(false))) })
	try("r_ge", func() { fmt.Println("r_ge", fmt.Sprint(r_ge(true)), fmt.Sprint(r_ge(false))) })
	try("r_gec", func() { fmt.Println("r_gec", fmt.Sprint(r_gec(true)), fmt.Sprint(r_gec(false))) })
	try("r_gh", func() { fmt.Println("r_gh", fmt.Sprint(r_gh(true)), fmt.Sprint(r_gh(false))) })
	try("r_ghc", func() { fmt.Println("r_ghc", fmt.Sprint(r_ghc(true)), fmt.Sprint(r_ghc(false))) })
	try("r_is", func() { fmt.Println("r_is", fmt.Sprint(r_is(true)), fmt.Sprint(r_is(false))) })
	try("r_isc", func() { fmt.Println("r_isc", fmt.Sprint(r_isc(true)), fmt.Sprint(r_isc(false))) })
	try("r_if", func() { fmt.Println("r_if", fmt.Sprint(r_if(true)), fmt.Sprint(r_if(false))) })
	try("r_ifc", func() { fmt.Println("r_ifc", fmt.Sprint(r_ifc(true)), fmt.Sprint(r_ifc(false))) })
	try("r_ig", func() { fmt.Println("r_ig", fmt.Sprint(r_ig(true)), fmt.Sprint(r_ig(false))) })
	try("r_igc", func() { fmt.Println("r_igc", fmt.Sprint(r_igc(true)), fmt.Sprint(r_igc(false))) })
	try("r_ii", func() { fmt.Println("r_ii", fmt.Sprint(r_ii(true)), fmt.Sprint(r_ii(false))) })
	try("r_iic", func() { fmt.Println("r_iic", fmt.Sprint(r_iic(true)), fmt.Sprint(r_iic(false))) })
	try("r_ib", func() { fmt.Println("r_ib", fmt.Sprint(r_ib(true)), fmt.Sprint(r_ib(false))) })
	try("r_ibc", func() { fmt.Println("r_ibc", fmt.Sprint(r_ibc(true)), fmt.Sprint(r_ibc(false))) })
	try("r_ie", func() { fmt.Println("r_ie", fmt.Sprint(r_ie(true)), fmt.Sprint(r_ie(false))) })
	try("r_iec", func() { fmt.Println("r_iec", fmt.Sprint(r_iec(true)), fmt.Sprint(r_iec(false))) })
	try("r_ih", func() { fmt.Println("r_ih", fmt.Sprint(r_ih(true)), fmt.Sprint(r_ih(false))) })
	try("r_ihc", func() { fmt.Println("r_ihc", fmt.Sprint(r_ihc(true)), fmt.Sprint(r_ihc(false))) })
	try("r_bs", func() { fmt.Println("r_bs", fmt.Sprint(r_bs(true)), fmt.Sprint(r_bs(false))) })
	try("r_bsc", func() { fmt.Println("r_bsc", fmt.Sprint(r_bsc(true)), fmt.Sprint(r_bsc(false))) })
	try("r_bf", func() { fmt.Println("r_bf", fmt.Sprint(r_bf(true)), fmt.Sprint(r_bf(false))) })
	try("r_bfc", func() { fmt.Println("r_bfc", fmt.Sprint(r_bfc(true)), fmt.Sprint(r_bfc(false))) })
	try("r_bg", func() { fmt.Println("r_bg", fmt.Sprint(r_bg(true)), fmt.Sprint(r_bg(false))) })
	try("r_bgc", func() { fmt.Println("r_bgc", fmt.Sprint(r_bgc(true)), fmt.Sprint(r_bgc(false))) })
	try("r_bi", func() { fmt.Println("r_bi", fmt.Sprint(r_bi(true)), fmt.Sprint(r_bi(false))) })
	try("r_bic", func() { fmt.Println("r_bic", fmt.Sprint(r_bic(true)), fmt.Sprint(r_bic(false))) })
	try("r_bb", func() { fmt.Println("r_bb", fmt.Sprint(r_bb(true)), fmt.Sprint(r_bb(false))) })
	try("r_bbc", func() { fmt.Println("r_bbc", fmt.Sprint(r_bbc(true)), fmt.Sprint(r_bbc(false))) })
	try("r_be", func() { fmt.Println("r_be", fmt.Sprint(r_be(true)), fmt.Sprint(r_be(false))) })
	try("r_bec", func() { fmt.Println("r_bec", fmt.Sprint(r_bec(true)), fmt.Sprint(r_bec(false))) })
	try("r_bh", func() { fmt.Println("r_bh", fmt.Sprint(r_bh(true)), fmt.Sprint(r_bh(false))) })
	try("r_bhc", func() { fmt.Println("r_bhc", fmt.Sprint(r_bhc(true)), fmt.Sprint(r_bhc(false))) })
	try("r_es", func() { fmt.Println("r_es", fmt.Sprint(r_es(true)), fmt.Sprint(r_es(false))) })
	try("r_esc", func() { fmt.Println("r_esc", fmt.Sprint(r_esc(true)), fmt.Sprint(r_esc(false))) })
	try("r_ef", func() { fmt.Println("r_ef", fmt.Sprint(r_ef(true)), fmt.Sprint(r_ef(false))) })
	try("r_efc", func() { fmt.Println("r_efc", fmt.Sprint(r_efc(true)), fmt.Sprint(r_efc(false))) })
	try("r_eg", func() { fmt.Println("r_eg", fmt.Sprint(r_eg(true)), fmt.Sprint(r_eg(false))) })
	try("r_egc", func() { fmt.Println("r_egc", fmt.Sprint(r_egc(true)), fmt.Sprint(r_egc(false))) })
	try("r_ei", func() { fmt.Println("r_ei", fmt.Sprint(r_ei(true)), fmt.Sprint(r_ei(false))) })
	try("r_eic", func() { fmt.Println("r_eic", fmt.Sprint(r_eic(true)), fmt.Sprint(r_eic(false))) })
	try("r_eb", func() { fmt.Println("r_eb", fmt.Sprint(r_eb(true)), fmt.Sprint(r_eb(false))) })
	try("r_ebc", func() { fmt.Println("r_ebc", fmt.Sprint(r_ebc(true)), fmt.Sprint(r_ebc(false))) })
	try("r_ee", func() { fmt.Println("r_ee", fmt.Sprint(r_ee(true)), fmt.Sprint(r_ee(false))) })
	try("r_eec", func() { fmt.Println("r_eec", fmt.Sprint(r_eec(true)), fmt.Sprint(r_eec(false))) })
	try("r_eh", func() { fmt.Println("r_eh", fmt.Sprint(r_eh(true)), fmt.Sprint(r_eh(false))) })
	try("r_ehc", func() { fmt.Println("r_ehc", fmt.Sprint(r_ehc(true)), fmt.Sprint(r_ehc(false))) })
	try("r_hs", func() { fmt.Println("r_hs", fmt.Sprint(r_hs(true)), fmt.Sprint(r_hs(false))) })
	try("r_hsc", func() { fmt.Println("r_hsc", fmt.Sprint(r_hsc(true)), fmt.Sprint(r_hsc(false))) })
	try("r_hf", func() { fmt.Println("r_hf", fmt.Sprint(r_hf(true)), fmt.Sprint(r_hf(false))) })
	try("r_hfc", func() { fmt.Println("r_hfc", fmt.Sprint(r_hfc(true)), fmt.Sprint(r_hfc(false))) })
	try("r_hg", func() { fmt.Println("r_hg", fmt.Sprint(r_hg(true)), fmt.Sprint(r_hg(false))) })
	try("r_hgc", func() { fmt.Println("r_hgc", fmt.Sprint(r_hgc(true)), fmt.Sprint(r_hgc(false))) })
	try("r_hi", func() { fmt.Println("r_hi", fmt.Sprint(r_hi(true)), fmt.Sprint(r_hi(false))) })
	try("r_hic", func() { fmt.Println("r_hic", fmt.Sprint(r_hic(true)), fmt.Sprint(r_hic(false))) })
	try("r_hb", func() { fmt.Println("r_hb", fmt.Sprint(r_hb(true)), fmt.Sprint(r_hb(false))) })
	try("r_hbc", func() { fmt.Println("r_hbc", fmt.Sprint(r_hbc(true)), fmt.Sprint(r_hbc(false))) })
	try("r_he", func() { fmt.Println("r_he", fmt.Sprint(r_he(true)), fmt.Sprint(r_he(false))) })
	try("r_hec", func() { fmt.Println("r_hec", fmt.Sprint(r_hec(true)), fmt.Sprint(r_hec(false))) })
	try("r_hh", func() { fmt.Println("r_hh", fmt.Sprint(r_hh(true)), fmt.Sprint(r_hh(false))) })
	try("r_hhc", func() { fmt.Println("r_hhc", fmt.Sprint(r_hhc(true)), fmt.Sprint(r_hhc(false))) })
	try("r_sss", func() { fmt.Println("r_sss", fmt.Sprint(r_sss(true)), fmt.Sprint(r_sss(false))) })
	try("r_sssc", func() { fmt.Println("r_sssc", fmt.Sprint(r_sssc(true)), fmt.Sprint(r_sssc(false))) })
	try("r_ssf", func() { fmt.Println("r_ssf", fmt.Sprint(r_ssf(true)), fmt.Sprint(r_ssf(false))) })
	try("r_ssfc", func() { fmt.Println("r_ssfc", fmt.Sprint(r_ssfc(true)), fmt.Sprint(r_ssfc(false))) })
	try("r_ssg", func() { fmt.Println("r_ssg", fmt.Sprint(r_ssg(true)), fmt.Sprint(r_ssg(false))) })
	try("r_ssgc", func() { fmt.Println("r_ssgc", fmt.Sprint(r_ssgc(true)), fmt.Sprint(r_ssgc(false))) })
	try("r_ssi", func() { fmt.Println("r_ssi", fmt.Sprint(r_ssi(true)), fmt.Sprint(r_ssi(false))) })
	try("r_ssic", func() { fmt.Println("r_ssic", fmt.Sprint(r_ssic(true)), fmt.Sprint(r_ssic(false))) })
	try("r_ssb", func() { fmt.Println("r_ssb", fmt.Sprint(r_ssb(true)), fmt.Sprint(r_ssb(false))) })
	try("r_ssbc", func() { fmt.Println("r_ssbc", fmt.Sprint(r_ssbc(true)), fmt.Sprint(r_ssbc(false))) })
	try("r_sse", func() { fmt.Println("r_sse", fmt.Sprint(r_sse(true)), fmt.Sprint(r_sse(false))) })
	try("r_ssec", func() { fmt.Println("r_ssec", fmt.Sprint(r_ssec(true)), fmt.Sprint(r_ssec(false))) })
	try("r_ssh", func() { fmt.Println("r_ssh", fmt.Sprint(r_ssh(true)), fmt.Sprint(r_ssh(false))) })
	try("r_sshc", func() { fmt.Println("r_sshc", fmt.Sprint(r_sshc(true)), fmt.Sprint(r_sshc(false))) })
	try("r_sfs", func() { fmt.Println("r_sfs", fmt.Sprint(r_sfs(true)), fmt.Sprint(r_sfs(false))) })
	try("r_sfsc", func() { fmt.Println("r_sfsc", fmt.Sprint(r_sfsc(true)), fmt.Sprint(r_sfsc(false))) })
	try("r_sff", func() { fmt.Println("r_sff", fmt.Sprint(r_sff(true)), fmt.Sprint(r_sff(false))) })
	try("r_sffc", func() { fmt.Println("r_sffc", fmt.Sprint(r_sffc(true)), fmt.Sprint(r_sffc(false))) })
	try("r_sfg", func() { fmt.Println("r_sfg", fmt.Sprint(r_sfg(true)), fmt.Sprint(r_sfg(false))) })
	try("r_sfgc", func() { fmt.Println("r_sfgc", fmt.Sprint(r_sfgc(true)), fmt.Sprint(r_sfgc(false))) })
	try("r_sfi", func() { fmt.Println("r_sfi", fmt.Sprint(r_sfi(true)), fmt.Sprint(r_sfi(false))) })
	try("r_sfic", func() { fmt.Println("r_sfic", fmt.Sprint(r_sfic(true)), fmt.Sprint(r_sfic(false))) })
	try("r_sfb", func() { fmt.Println("r_sfb", fmt.Sprint(r_sfb(true)), fmt.Sprint(r_sfb(false))) })
	try("r_sfbc", func() { fmt.Println("r_sfbc", fmt.Sprint(r_sfbc(true)), fmt.Sprint(r_sfbc(false))) })
	try("r_sfe", func() { fmt.Println("r_sfe", fmt.Sprint(r_sfe(true)), fmt.Sprint(r_sfe(false))) })
	try("r_sfec", func() { fmt.Println("r_sfec", fmt.Sprint(r_sfec(true)), fmt.Sprint(r_sfec(false))) })
	try("r_sfh", func() { fmt.Println("r_sfh", fmt.Sprint(r_sfh(true)), fmt.Sprint(r_sfh(false))) })
	try("r_sfhc", func() { fmt.Println("r_sfhc", fmt.Sprint(r_sfhc(true)), fmt.Sprint(r_sfhc(false))) })
	try("r_sgs", func() { fmt.Println("r_sgs", fmt.Sprint(r_sgs(true)), fmt.Sprint(r_sgs(false))) })
	try("r_sgsc", func() { fmt.Println("r_sgsc", fmt.Sprint(r_sgsc(true)), fmt.Sprint(r_sgsc(false))) })
	try("r_sgf", func() { fmt.Println("r_sgf", fmt.Sprint(r_sgf(true)), fmt.Sprint(r_sgf(false))) })
	try("r_sgfc", func() { fmt.Println("r_sgfc", fmt.Sprint(r_sgfc(true)), fmt.Sprint(r_sgfc(false))) })
	try("r_sgg", func() { fmt.Println("r_sgg", fmt.Sprint(r_sgg(true)), fmt.Sprint(r_sgg(false))) })
	try("r_sggc", func() { fmt.Println("r_sggc", fmt.Sprint(r_sggc(true)), fmt.Sprint(r_sggc(false))) })
	try("r_sgi", func() { fmt.Println("r_sgi", fmt.Sprint(r_sgi(true)), fmt.Sprint(r_sgi(false))) })
	try("r_sgic", func() { fmt.Println("r_sgic", fmt.Sprint(r_sgic(true)), fmt.Sprint(r_sgic(false))) })
	try("r_sgb", func() { fmt.Println("r_sgb", fmt.Sprint(r_sgb(true)), fmt.Sprint(r_sgb(false))) })
	try("r_sgbc", func() { fmt.Println("r_sgbc", fmt.Sprint(r_sgbc(true)), fmt.Sprint(r_sgbc(false))) })
	try("r_sge", func() { fmt.Println("r_sge", fmt.Sprint(r_sge(true)), fmt.Sprint(r_sge(false))) })
	try("r_sgec", func() { fmt.Println("r_sgec", fmt.Sprint(r_sgec(true)), fmt.Sprint(r_sgec(false))) })
	try("r_sgh", func() { fmt.Println("r_sgh", fmt.Sprint(r_sgh(true)), fmt.Sprint(r_sgh(false))) })
	try("r_sghc", func() { fmt.Println("r_sghc", fmt.Sprint(r_sghc(true)), fmt.Sprint(r_sghc(false))) })
	try("r_sis", func() { fmt.Println("r_sis", fmt.Sprint(r_sis(true)), fmt.Sprint(r_sis(false))) })
	try("r_sisc", func() { fmt.Println("r_sisc", fmt.Sprint(r_sisc(true)), fmt.Sprint(r_sisc(false))) })
	try("r_sif", func() { fmt.Println("r_sif", fmt.Sprint(r_sif(true)), fmt.Sprint(r_sif(false))) })
	try("r_sifc", func() { fmt.Println("r_sifc", fmt.Sprint(r_sifc(true)), fmt.Sprint(r_sifc(false))) })
	try("r_sig", func() { fmt.Println("r_sig", fmt.Sprint(r_sig(true)), fmt.Sprint(r_sig(false))) })
	try("r_sigc", func() { fmt.Println("r_sigc", fmt.Sprint(r_sigc(true)), fmt.Sprint(r_sigc(false))) })
	try("r_sii", func() { fmt.Println("r_sii", fmt.Sprint(r_sii(true)), fmt.Sprint(r_sii(false))) })
	try("r_siic", func() { fmt.Println("r_siic", fmt.Sprint(r_siic(true)), fmt.Sprint(r_siic(false))) })
	try("r_sib", func() { fmt.Println("r_sib", fmt.Sprint(r_sib(true)), fmt.Sprint(r_sib(false))) })
	try("r_sibc", func() { fmt.Println("r_sibc", fmt.Sprint(r_sibc(true)), fmt.Sprint(r_sibc(false))) })
	try("r_sie", func() { fmt.Println("r_sie", fmt.Sprint(r_sie(true)), fmt.Sprint(r_sie(false))) })
	try("r_siec", func() { fmt.Println("r_siec", fmt.Sprint(r_siec(true)), fmt.Sprint(r_siec(false))) })
	try("r_sih", func() { fmt.Println("r_sih", fmt.Sprint(r_sih(true)), fmt.Sprint(r_sih(false))) })
	try("r_sihc", func() { fmt.Println("r_sihc", fmt.Sprint(r_sihc(true)), fmt.Sprint(r_sihc(false))) })
	try("r_sbs", func() { fmt.Println("r_sbs", fmt.Sprint(r_sbs(true)), fmt.Sprint(r_sbs(false))) })
	try("r_sbsc", func() { fmt.Println("r_sbsc", fmt.Sprint(r_sbsc(true)), fmt.Sprint(r_sbsc(false))) })
	try("r_sbf", func() { fmt.Println("r_sbf", fmt.Sprint(r_sbf(true)), fmt.Sprint(r_sbf(false))) })
	try("r_sbfc", func() { fmt.Println("r_sbfc", fmt.Sprint(r_sbfc(true)), fmt.Sprint(r_sbfc(false))) })
	try("r_sbg", func() { fmt.Println("r_sbg", fmt.Sprint(r_sbg(true)), fmt.Sprint(r_sbg(false))) })
	try("r_sbgc", func() { fmt.Println("r_sbgc", fmt.Sprint(r_sbgc(true)), fmt.Sprint(r_sbgc(false))) })
	try("r_sbi", func() { fmt.Println("r_sbi", fmt.Sprint(r_sbi(true)), fmt.Sprint(r_sbi(false))) })
	try("r_sbic", func() { fmt.Println("r_sbic", fmt.Sprint(r_sbic(true)), fmt.Sprint(r_sbic(false))) })
	try("r_sbb", func() { fmt.Println("r_sbb", fmt.Sprint(r_sbb(true)), fmt.Sprint(r_sbb(false))) })
	try("r_sbbc", func() { fmt.Println("r_sbbc", fmt.Sprint(r_sbbc(true)), fmt.Sprint(r_sbbc(false))) })
	try("r_sbe", func() { fmt.Println("r_sbe", fmt.Sprint(r_sbe(true)), fmt.Sprint(r_sbe(false))) })
	try("r_sbec", func() { fmt.Println("r_sbec", fmt.Sprint(r_sbec(true)), fmt.Sprint(r_sbec(false))) })
	try("r_sbh", func() { fmt.Println("r_sbh", fmt.Sprint(r_sbh(true)), fmt.Sprint(r_sbh(false))) })
	try("r_sbhc", func() { fmt.Println("r_sbhc", fmt.Sprint(r_sbhc(true)), fmt.Sprint(r_sbhc(false))) })
	try("r_ses", func() { fmt.Println("r_ses", fmt.Sprint(r_ses(true)), fmt.Sprint(r_ses(false))) })
	try("r_sesc", func() { fmt.Println("r_sesc", fmt.Sprint(r_sesc(true)), fmt.Sprint(r_sesc(false))) })
	try("r_sef", func() { fmt.Println("r_sef", fmt.Sprint(r_sef(true)), fmt.Sprint(r_sef(false))) })
	try("r_sefc", func() { fmt.Println("r_sefc", fmt.Sprint(r_sefc(true)), fmt.Sprint(r_sefc(false))) })
	try("r_seg", func() { fmt.Println("r_seg", fmt.Sprint(r_seg(true)), fmt.Sprint(r_seg(false))) })
	try("r_segc", func() { fmt.Println("r_segc", fmt.Sprint(r_segc(true)), fmt.Sprint(r_segc(false))) })
	try("r_sei", func() { fmt.Println("r_sei", fmt.Sprint(r_sei(true)), fmt.Sprint(r_sei(false))) })
	try("r_seic", func() { fmt.Println("r_seic", fmt.Sprint(r_seic(true)), fmt.Sprint(r_seic(false))) })
	try("r_seb", func() { fmt.Println("r_seb", fmt.Sprint(r_seb(true)), fmt.Sprint(r_seb(false))) })
	try("r_sebc", func() { fmt.Println("r_sebc", fmt.Sprint(r_sebc(true)), fmt.Sprint(r_sebc(false))) })
	try("r_see", func() { fmt.Println("r_see", fmt.Sprint(r_see(true)), fmt.Sprint(r_see(false))) })
	try("r_seec", func() { fmt.Println("r_seec", fmt.Sprint(r_seec(true)), fmt.Sprint(r_seec(false))) })
	try("r_seh", func() { fmt.Println("r_seh", fmt.Sprint(r_seh(true)), fmt.Sprint(r_seh(false))) })
	try("r_sehc", func() { fmt.Println("r_sehc", fmt.Sprint(r_sehc(true)), fmt.Sprint(r_sehc(false))) })
	try("r_shs", func() { fmt.Println("r_shs", fmt.Sprint(r_shs(true)), fmt.Sprint(r_shs(false))) })
	try("r_shsc", func() { fmt.Println("r_shsc", fmt.Sprint(r_shsc(true)), fmt.Sprint(r_shsc(false))) })
	try("r_shf", func() { fmt.Println("r_shf", fmt.Sprint(r_shf(true)), fmt.Sprint(r_shf(false))) })
	try("r_shfc", func() { fmt.Println("r_shfc", fmt.Sprint(r_shfc(true)), fmt.Sprint(r_shfc(false))) })
	try("r_shg", func() { fmt.Println("r_shg", fmt.Sprint(r_shg(true)), fmt.Sprint(r_shg(false))) })
	try("r_shgc", func() { fmt.Println("r_shgc", fmt.Sprint(r_shgc(true)), fmt.Sprint(r_shgc(false))) })
	try("r_shi", func() { fmt.Println("r_shi", fmt.Sprint(r_shi(true)), fmt.Sprint(r_shi(false))) })
	try("r_shic", func() { fmt.Println("r_shic", fmt.Sprint(r_shic(true)), fmt.Sprint(r_shic(false))) })
	try("r_shb", func() { fmt.Println("r_shb", fmt.Sprint(r_shb(true)), fmt.Sprint(r_shb(false))) })
	try("r_shbc", func() { fmt.Println("r_shbc", fmt.Sprint(r_shbc(true)), fmt.Sprint(r_shbc(false))) })
	try("r_she", func() { fmt.Println("r_she", fmt.Sprint(r_she(true)), fmt.Sprint(r_she(false))) })
	try("r_shec", func() { fmt.Println("r_shec", fmt.Sprint(r_shec(true)), fmt.Sprint(r_shec(false))) })
	try("r_shh", func() { fmt.Println("r_shh", fmt.Sprint(r_shh(true)), fmt.Sprint(r_shh(false))) })
	try("r_shhc", func() { fmt.Println("r_shhc", fmt.Sprint(r_shhc(true)), fmt.Sprint(r_shhc(false))) })
	try("r_fss", func() { fmt.Println("r_fss", fmt.Sprint(r_fss(true)), fmt.Sprint(r_fss(false))) })
	try("r_fssc", func() { fmt.Println("r_fssc", fmt.Sprint(r_fssc(true)), fmt.Sprint(r_fssc(false))) })
	try("r_fsf", func() { fmt.Println("r_fsf", fmt.Sprint(r_fsf(true)), fmt.Sprint(r_fsf(false))) })
	try("r_fsfc", func() { fmt.Println("r_fsfc", fmt.Sprint(r_fsfc(true)), fmt.Sprint(r_fsfc(false))) })
	try("r_fsg", func() { fmt.Println("r_fsg", fmt.Sprint(r_fsg(true)), fmt.Sprint(r_fsg(false))) })
	try("r_fsgc", func() { fmt.Println("r_fsgc", fmt.Sprint(r_fsgc(true)), fmt.Sprint(r_fsgc(false))) })
	try("r_fsi", func() { fmt.Println("r_fsi", fmt.Sprint(r_fsi(true)), fmt.Sprint(r_fsi(false))) })
	try("r_fsic", func() { fmt.Println("r_fsic", fmt.Sprint(r_fsic(true)), fmt.Sprint(r_fsic(false))) })
	try("r_fsb", func() { fmt.Println("r_fsb", fmt.Sprint(r_fsb(true)), fmt.Sprint(r_fsb(false))) })
	try("r_fsbc", func() { fmt.Println("r_fsbc", fmt.Sprint(r_fsbc(true)), fmt.Sprint(r_fsbc(false))) })
	try("r_fse", func() { fmt.Println("r_fse", fmt.Sprint(r_fse(true)), fmt.Sprint(r_fse(false))) })
	try("r_fsec", func() { fmt.Println("r_fsec", fmt.Sprint(r_fsec(true)), fmt.Sprint(r_fsec(false))) })
	try("r_fsh", func() { fmt.Println("r_fsh", fmt.Sprint(r_fsh(true)), fmt.Sprint(r_fsh(false))) })
	try("r_fshc", func() { fmt.Println("r_fshc", fmt.Sprint(r_fshc(true)), fmt.Sprint(r_fshc(false))) })
	try("r_ffs", func() { fmt.Println("r_ffs", fmt.Sprint(r_ffs(true)), fmt.Sprint(r_ffs(false))) })
	try("r_ffsc", func() { fmt.Println("r_ffsc", fmt.Sprint(r_ffsc(true)), fmt.Sprint(r_ffsc(false))) })
	try("r_fff", func() { fmt.Println("r_fff", fmt.Sprint(r_fff(true)), fmt.Sprint(r_fff(false))) })
	try("r_fffc", func() { fmt.Println("r_fffc", fmt.Sprint(r_fffc(true)), fmt.Sprint(r_fffc(false))) })
	try("r_ffg", func() { fmt.Println("r_ffg", fmt.Sprint(r_ffg(true)), fmt.Sprint(r_ffg(false))) })
	try("r_ffgc", func() { fmt.Println("r_ffgc", fmt.Sprint(r_ffgc(true)), fmt.Sprint(r_ffgc(false))) })
	try("r_ffi", func() { fmt.Println("r_ffi", fmt.Sprint(r_ffi(true)), fmt.Sprint(r_ffi(false))) })
	try("r_ffic", func() { fmt.Println("r_ffic", fmt.Sprint(r_ffic(true)), fmt.Sprint(r_ffic(false))) })
	try("r_ffb", func() { fmt.Println("r_ffb", fmt.Sprint(r_ffb(true)), fmt.Sprint(r_ffb(false))) })
	try("r_ffbc", func() { fmt.Println("r_ffbc", fmt.Sprint(r_ffbc(true)), fmt.Sprint(r_ffbc(false))) })
	try("r_ffe", func() { fmt.Println("r_ffe", fmt.Sprint(r_ffe(true)), fmt.Sprint(r_ffe(false))) })
	try("r_ffec", func() { fmt.Println("r_ffec", fmt.Sprint(r_ffec(true)), fmt.Sprint(r_ffec(false))) })
	try("r_ffh", func() { fmt.Println("r_ffh", fmt.Sprint(r_ffh(true)), fmt.Sprint(r_ffh(false))) })
	try("r_ffhc", func() { fmt.Println("r_ffhc", fmt.Sprint(r_ffhc(true)), fmt.Sprint(r_ffhc(false))) })
	try("r_fgs", func() { fmt.Println("r_fgs", fmt.Sprint(r_fgs(true)), fmt.Sprint(r_fgs(false))) })
	try("r_fgsc", func() { fmt.Println("r_fgsc", fmt.Sprint(r_fgsc(true)), fmt.Sprint(r_fgsc(false))) })
	try("r_fgf", func() { fmt.Println("r_fgf", fmt.Sprint(r_fgf(true)), fmt.Sprint(r_fgf(false))) })
	try("r_fgfc", func() { fmt.Println("r_fgfc", fmt.Sprint(r_fgfc(true)), fmt.Sprint(r_fgfc(false))) })
	try("r_fgg", func() { fmt.Println("r_fgg", fmt.Sprint(r_fgg(true)), fmt.Sprint(r_fgg(false))) })
	try("r_fggc", func() { fmt.Println("r_fggc", fmt.Sprint(r_fggc(true)), fmt.Sprint(r_fggc(false))) })
	try("r_fgi", func() { fmt.Println("r_fgi", fmt.Sprint(r_fgi(true)), fmt.Sprint(r_fgi(false))) })
	try("r_fgic", func() { fmt.Println("r_fgic", fmt.Sprint(r_fgic(true)), fmt.Sprint(r_fgic(false))) })
	try("r_fgb", func() { fmt.Println("r_fgb", fmt.Sprint(r_fgb(true)), fmt.Sprint(r_fgb(false))) })
	try("r_fgbc", func() { fmt.Println("r_fgbc", fmt.Sprint(r_fgbc(true)), fmt.Sprint(r_fgbc(false))) })
	try("r_fge", func() { fmt.Println("r_fge", fmt.Sprint(r_fge(true)), fmt.Sprint(r_fge(false))) })
	try("r_fgec", func() { fmt.Println("r_fgec", fmt.Sprint(r_fgec(true)), fmt.Sprint(r_fgec(false))) })
	try("r_fgh", func() { fmt.Println("r_fgh", fmt.Sprint(r_fgh(true)), fmt.Sprint(r_fgh(false))) })
	try("r_fghc", func() { fmt.Println("r_fghc", fmt.Sprint(r_fghc(true)), fmt.Sprint(r_fghc(false))) })
	try("r_fis", func() { fmt.Println("r_fis", fmt.Sprint(r_fis(true)), fmt.Sprint(r_fis(false))) })
	try("r_fisc", func() { fmt.Println("r_fisc", fmt.Sprint(r_fisc(true)), fmt.Sprint(r_fisc(false))) })
	try("r_fif", func() { fmt.Println("r_fif", fmt.Sprint(r_fif(true)), fmt.Sprint(r_fif(false))) })
	try("r_fifc", func() { fmt.Println("r_fifc", fmt.Sprint(r_fifc(true)), fmt.Sprint(r_fifc(false))) })
	try("r_fig", func() { fmt.Println("r_fig", fmt.Sprint(r_fig(true)), fmt.Sprint(r_fig(false))) })
	try("r_figc", func() { fmt.Println("r_figc", fmt.Sprint(r_figc(true)), fmt.Sprint(r_figc(false))) })
	try("r_fii", func() { fmt.Println("r_fii", fmt.Sprint(r_fii(true)), fmt.Sprint(r_fii(false))) })
	try("r_fiic", func() { fmt.Println("r_fiic", fmt.Sprint(r_fiic(true)), fmt.Sprint(r_fiic(false))) })
	try("r_fib", func() { fmt.Println("r_fib", fmt.Sprint(r_fib(true)), fmt.Sprint(r_fib(false))) })
	try("r_fibc", func() { fmt.Println("r_fibc", fmt.Sprint(r_fibc(true)), fmt.Sprint(r_fibc(false))) })
	try("r_fie", func() { fmt.Println("r_fie", fmt.Sprint(r_fie(true)), fmt.Sprint(r_fie(false))) })
	try("r_fiec", func() { fmt.Println("r_fiec", fmt.Sprint(r_fiec(true)), fmt.Sprint(r_fiec(false))) })
	try("r_fih", func() { fmt.Println("r_fih", fmt.Sprint(r_fih(true)), fmt.Sprint(r_fih(false))) })
	try("r_fihc", func() { fmt.Println("r_fihc", fmt.Sprint(r_fihc(true)), fmt.Sprint(r_fihc(false))) })
	try("r_fbs", func() { fmt.Println("r_fbs", fmt.Sprint(r_fbs(true)), fmt.Sprint(r_fbs(false))) })
	try("r_fbsc", func() { fmt.Println("r_fbsc", fmt.Sprint(r_fbsc(true)), fmt.Sprint(r_fbsc(false))) })
	try("r_fbf", func() { fmt.Println("r_fbf", fmt.Sprint(r_fbf(true)), fmt.Sprint(r_fbf(false))) })
	try("r_fbfc", func() { fmt.Println("r_fbfc", fmt.Sprint(r_fbfc(true)), fmt.Sprint(r_fbfc(false))) })
	try("r_fbg", func() { fmt.Println("r_fbg", fmt.Sprint(r_fbg(true)), fmt.Sprint(r_fbg(false))) })
	try("r_fbgc", func() { fmt.Println("r_fbgc", fmt.Sprint(r_fbgc(true)), fmt.Sprint(r_fbgc(false))) })
	try("r_fbi", func() { fmt.Println("r_fbi", fmt.Sprint(r_fbi(true)), fmt.Sprint(r_fbi(false))) })
	try("r_fbic", func() { fmt.Println("r_fbic", fmt.Sprint(r_fbic(true)), fmt.Sprint(r_fbic(false))) })
	try("r_fbb", func() { fmt.Println("r_fbb", fmt.Sprint(r_fbb(true)), fmt.Sprint(r_fbb(false))) })
	try("r_fbbc", func() { fmt.Println("r_fbbc", fmt.Sprint(r_fbbc(true)), fmt.Sprint(r_fbbc(false))) })
	try("r_fbe", func() { fmt.Println("r_fbe", fmt.Sprint(r_fbe(true)), fmt.Sprint(r_fbe(false))) })
	try("r_fbec", func() { fmt.Println("r_fbec", fmt.Sprint(r_fbec(true)), fmt.Sprint(r_fbec(false))) })
	try("r_fbh", func() { fmt.Println("r_fbh", fmt.Sprint(r_fbh(true)), fmt.Sprint(r_fbh(false))) })
	try("r_fbhc", func() { fmt.Println("r_fbhc", fmt.Sprint(r_fbhc(true)), fmt.Sprint(r_fbhc(false))) })
	try("r_fes", func() { fmt.Println("r_fes", fmt.Sprint(r_fes(true)), fmt.Sprint(r_fes(false))) })
	try("r_fesc", func() { fmt.Println("r_fesc", fmt.Sprint(r_fesc(true)), fmt.Sprint(r_fesc(false))) })
	try("r_fef", func() { fmt.Println("r_fef", fmt.Sprint(r_fef(true)), fmt.Sprint(r_fef(false))) })
	try("r_fefc", func() { fmt.Println("r_fefc", fmt.Sprint(r_fefc(true)), fmt.Sprint(r_fefc(false))) })
	try("r_feg", func() { fmt.Println("r_feg", fmt.Sprint(r_feg(true)), fmt.Sprint(r_feg(false))) })
	try("r_fegc", func() { fmt.Println("r_fegc", fmt.Sprint(r_fegc(true)), fmt.Sprint(r_fegc(false))) })
	try("r_fei", func() { fmt.Println("r_fei", fmt.Sprint(r_fei(true)), fmt.Sprint(r_fei(false))) })
	try("r_feic", func() { fmt.Println("r_feic", fmt.Sprint(r_feic(true)), fmt.Sprint(r_feic(false))) })
	try("r_feb", func() { fmt.Println("r_feb", fmt.Sprint(r_feb(true)), fmt.Sprint(r_feb(false))) })
	try("r_febc", func() { fmt.Println("r_febc", fmt.Sprint(r_febc(true)), fmt.Sprint(r_febc(false))) })
	try("r_fee", func() { fmt.Println("r_fee", fmt.Sprint(r_fee(true)), fmt.Sprint(r_fee(false))) })
	try("r_feec", func() { fmt.Println("r_feec", fmt.Sprint(r_feec(true)), fmt.Sprint(r_feec(false))) })
	try("r_feh", func() { fmt.Println("r_feh", fmt.Sprint(r_feh(true)), fmt.Sprint(r_feh(false))) })
	try("r_fehc", func() { fmt.Println("r_fehc", fmt.Sprint(r_fehc(true)), fmt.Sprint(r_fehc(false))) })
	try("r_fhs", func() { fmt.Println("r_fhs", fmt.Sprint(r_fhs(true)), fmt.Sprint(r_fhs(false))) })
	try("r_fhsc", func() { fmt.Println("r_fhsc", fmt.Sprint(r_fhsc(true)), fmt.Sprint(r_fhsc(false))) })
	try("r_fhf", func() { fmt.Println("r_fhf", fmt.Sprint(r_fhf(true)), fmt.Sprint(r_fhf(false))) })
	try("r_fhfc", func() { fmt.Println("r_fhfc", fmt.Sprint(r_fhfc(true)), fmt.Sprint(r_fhfc(false))) })
	try("r_fhg", func() { fmt.Println("r_fhg", fmt.Sprint(r_fhg(true)), fmt.Sprint(r_fhg(false))) })
	try("r_fhgc", func() { fmt.Println("r_fhgc", fmt.Sprint(r_fhgc(true)), fmt.Sprint(r_fhgc(false))) })
	try("r_fhi", func() { fmt.Println("r_fhi", fmt.Sprint(r_fhi(true)), fmt.Sprint(r_fhi(false))) })
	try("r_fhic", func() { fmt.Println("r_fhic", fmt.Sprint(r_fhic(true)), fmt.Sprint(r_fhic(false))) })
	try("r_fhb", func() { fmt.Println("r_fhb", fmt.Sprint(r_fhb(true)), fmt.Sprint(r_fhb(false))) })
	try("r_fhbc", func() { fmt.Println("r_fhbc", fmt.Sprint(r_fhbc(true)), fmt.Sprint(r_fhbc(false))) })
	try("r_fhe", func() { fmt.Println("r_fhe", fmt.Sprint(r_fhe(true)), fmt.Sprint(r_fhe(false))) })
	try("r_fhec", func() { fmt.Println("r_fhec", fmt.Sprint(r_fhec(true)), fmt.Sprint(r_fhec(false))) })
	try("r_fhh", func() { fmt.Println("r_fhh", fmt.Sprint(r_fhh(true)), fmt.Sprint(r_fhh(false))) })
	try("r_fhhc", func() { fmt.Println("r_fhhc", fmt.Sprint(r_fhhc(true)), fmt.Sprint(r_fhhc(false))) })
	try("r_gss", func() { fmt.Println("r_gss", fmt.Sprint(r_gss(true)), fmt.Sprint(r_gss(false))) })
	try("r_gssc", func() { fmt.Println("r_gssc", fmt.Sprint(r_gssc(true)), fmt.Sprint(r_gssc(false))) })
	try("r_gsf", func() { fmt.Println("r_gsf", fmt.Sprint(r_gsf(true)), fmt.Sprint(r_gsf(false))) })
	try("r_gsfc", func() { fmt.Println("r_gsfc", fmt.Sprint(r_gsfc(true)), fmt.Sprint(r_gsfc(false))) })
	try("r_gsg", func() { fmt.Println("r_gsg", fmt.Sprint(r_gsg(true)), fmt.Sprint(r_gsg(false))) })
	try("r_gsgc", func() { fmt.Println("r_gsgc", fmt.Sprint(r_gsgc(true)), fmt.Sprint(r_gsgc(false))) })
	try("r_gsi", func() { fmt.Println("r_gsi", fmt.Sprint(r_gsi(true)), fmt.Sprint(r_gsi(false))) })
	try("r_gsic", func() { fmt.Println("r_gsic", fmt.Sprint(r_gsic(true)), fmt.Sprint(r_gsic(false))) })
	try("r_gsb", func() { fmt.Println("r_gsb", fmt.Sprint(r_gsb(true)), fmt.Sprint(r_gsb(false))) })
	try("r_gsbc", func() { fmt.Println("r_gsbc", fmt.Sprint(r_gsbc(true)), fmt.Sprint(r_gsbc(false))) })
	try("r_gse", func() { fmt.Println("r_gse", fmt.Sprint(r_gse(true)), fmt.Sprint(r_gse(false))) })
	try("r_gsec", func() { fmt.Println("r_gsec", fmt.Sprint(r_gsec(true)), fmt.Sprint(r_gsec(false))) })
	try("r_gsh", func() { fmt.Println("r_gsh", fmt.Sprint(r_gsh(true)), fmt.Sprint(r_gsh(false))) })
	try("r_gshc", func() { fmt.Println("r_gshc", fmt.Sprint(r_gshc(true)), fmt.Sprint(r_gshc(false))) })
	try("r_gfs", func() { fmt.Println("r_gfs", fmt.Sprint(r_gfs(true)), fmt.Sprint(r_gfs(false))) })
	try("r_gfsc", func() { fmt.Println("r_gfsc", fmt.Sprint(r_gfsc(true)), fmt.Sprint(r_gfsc(false))) })
	try("r_gff", func() { fmt.Println("r_gff", fmt.Sprint(r_gff(true)), fmt.Sprint(r_gff(false))) })
	try("r_gffc", func() { fmt.Println("r_gffc", fmt.Sprint(r_gffc(true)), fmt.Sprint(r_gffc(false))) })
	try("r_gfg", func() { fmt.Println("r_gfg", fmt.Sprint(r_gfg(true)), fmt.Sprint(r_gfg(false))) })
	try("r_gfgc", func() { fmt.Println("r_gfgc", fmt.Sprint(r_gfgc(true)), fmt.Sprint(r_gfgc(false))) })
	try("r_gfi", func() { fmt.Println("r_gfi", fmt.Sprint(r_gfi(true)), fmt.Sprint(r_gfi(false))) })
	try("r_gfic", func() { fmt.Println("r_gfic", fmt.Sprint(r_gfic(true)), fmt.Sprint(r_gfic(false))) })
	try("r_gfb", func() { fmt.Println("r_gfb", fmt.Sprint(r_gfb(true)), fmt.Sprint(r_gfb(false))) })
	try("r_gfbc", func() { fmt.Println("r_gfbc", fmt.Sprint(r_gfbc(true)), fmt.Sprint(r_gfbc(false))) })
	try("r_gfe", func() { fmt.Println("r_gfe", fmt.Sprint(r_gfe(true)), fmt.Sprint(r_gfe(false))) })
	try("r_gfec", func() { fmt.Println("r_gfec", fmt.Sprint(r_gfec(true)), fmt.Sprint(r_gfec(false))) })
	try("r_gfh", func() { fmt.Println("r_gfh", fmt.Sprint(r_gfh(true)), fmt.Sprint(r_gfh(false))) })
	try("r_gfhc", func() { fmt.Println("r_gfhc", fmt.Sprint(r_gfhc(true)), fmt.Sprint(r_gfhc(false))) })
	try("r_ggs", func() { fmt.Println("r_ggs", fmt.Sprint(r_ggs(true)), fmt.Sprint(r_ggs(false))) })
	try("r_ggsc", func() { fmt.Println("r_ggsc", fmt.Sprint(r_ggsc(true)), fmt.Sprint(r_ggsc(false))) })
	try("r_ggf", func() { fmt.Println("r_ggf", fmt.Sprint(r_ggf(true)), fmt.Sprint(r_ggf(false))) })
	try("r_ggfc", func() { fmt.Println("r_ggfc", fmt.Sprint(r_ggfc(true)), fmt.Sprint(r_ggfc(false))) })
	try("r_ggg", func() { fmt.Println("r_ggg", fmt.Sprint(r_ggg(true)), fmt.Sprint(r_ggg(false))) })
	try("r_gggc", func() { fmt.Println("r_gggc", fmt.Sprint(r_gggc(true)), fmt.Sprint(r_gggc(false))) })
	try("r_ggi", func() { fmt.Println("r_ggi", fmt.Sprint(r_ggi(true)), fmt.Sprint(r_ggi(false))) })
	try("r_ggic", func() { fmt.Println("r_ggic", fmt.Sprint(r_ggic(true)), fmt.Sprint(r_ggic(false))) })
	try("r_ggb", func() { fmt.Println("r_ggb", fmt.Sprint(r_ggb(true)), fmt.Sprint(r_ggb(false))) })
	try("r_ggbc", func() { fmt.Println("r_ggbc", fmt.Sprint(r_ggbc(true)), fmt.Sprint(r_ggbc(false))) })
	try("r_gge", func() { fmt.Println("r_gge", fmt.Sprint(r_gge(true)), fmt.Sprint(r_gge(false))) })
	try("r_ggec", func() { fmt.Println("r_ggec", fmt.Sprint(r_ggec(true)), fmt.Sprint(r_ggec(false))) })
	try("r_ggh", func() { fmt.Println("r_ggh", fmt.Sprint(r_ggh(true)), fmt.Sprint(r_ggh(false))) })
	try("r_gghc", func() { fmt.Println("r_gghc", fmt.Sprint(r_gghc(true)), fmt.Sprint(r_gghc(false))) })
	try("r_gis", func() { fmt.Println("r_gis", fmt.Sprint(r_gis(true)), fmt.Sprint(r_gis(false))) })
	try("r_gisc", func() { fmt.Println("r_gisc", fmt.Sprint(r_gisc(true)), fmt.Sprint(r_gisc(false))) })
	try("r_gif", func() { fmt.Println("r_gif", fmt.Sprint(r_gif(true)), fmt.Sprint(r_gif(false))) })
	try("r_gifc", func() { fmt.Println("r_gifc", fmt.Sprint(r_gifc(true)), fmt.Sprint(r_gifc(false))) })
	try("r_gig", func() { fmt.Println("r_gig", fmt.Sprint(r_gig(true)), fmt.Sprint(r_gig(false))) })
	try("r_gigc", func() { fmt.Println("r_gigc", fmt.Sprint(r_gigc(true)), fmt.Sprint(r_gigc(false))) })
	try("r_gii", func() { fmt.Println("r_gii", fmt.Sprint(r_gii(true)), fmt.Sprint(r_gii(false))) })
	try("r_giic", func() { fmt.Println("r_giic", fmt.Sprint(r_giic(true)), fmt.Sprint(r_giic(false))) })
	try("r_gib", func() { fmt.Println("r_gib", fmt.Sprint(r_gib(true)), fmt.Sprint(r_gib(false))) })
	try("r_gibc", func() { fmt.Println("r_gibc", fmt.Sprint(r_gibc(true)), fmt.Sprint(r_gibc(false))) })
	try("r_gie", func() { fmt.Println("r_gie", fmt.Sprint(r_gie(true)), fmt.Sprint(r_gie(false))) })
	try("r_giec", func() { fmt.Println("r_giec", fmt.Sprint(r_giec(true)), fmt.Sprint(r_giec(false))) })
	try("r_gih", func() { fmt.Println("r_gih", fmt.Sprint(r_gih(true)), fmt.Sprint(r_gih(false))) })
	try("r_gihc", func() { fmt.Println("r_gihc", fmt.Sprint(r_gihc(true)), fmt.Sprint(r_gihc(false))) })
	try("r_gbs", func() { fmt.Println("r_gbs", fmt.Sprint(r_gbs(true)), fmt.Sprint(r_gbs(false))) })
	try("r_gbsc", func() { fmt.Println("r_gbsc", fmt.Sprint(r_gbsc(true)), fmt.Sprint(r_gbsc(false))) })
	try("r_gbf", func() { fmt.Println("r_gbf", fmt.Sprint(r_gbf(true)), fmt.Sprint(r_gbf(false))) })
	try("r_gbfc", func() { fmt.Println("r_gbfc", fmt.Sprint(r_gbfc(true)), fmt.Sprint(r_gbfc(false))) })
	try("r_gbg", func() { fmt.Println("r_gbg", fmt.Sprint(r_gbg(true)), fmt.Sprint(r_gbg(false))) })
	try("r_gbgc", func() { fmt.Println("r_gbgc", fmt.Sprint(r_gbgc(true)), fmt.Sprint(r_gbgc(false))) })
	try("r_gbi", func() { fmt.Println("r_gbi", fmt.Sprint(r_gbi(true)), fmt.Sprint(r_gbi(false))) })
	try("r_gbic", func() { fmt.Println("r_gbic", fmt.Sprint(r_gbic(true)), fmt.Sprint(r_gbic(false))) })
	try("r_gbb", func() { fmt.Println("r_gbb", fmt.Sprint(r_gbb(true)), fmt.Sprint(r_gbb(false))) })
	try("r_gbbc", func() { fmt.Println("r_gbbc", fmt.Sprint(r_gbbc(true)), fmt.Sprint(r_gbbc(false))) })
	try("r_gbe", func() { fmt.Println("r_gbe", fmt.Sprint(r_gbe(true)), fmt.Sprint(r_gbe(false))) })
	try("r_gbec", func() { fmt.Println("r_gbec", fmt.Sprint(r_gbec(true)), fmt.Sprint(r_gbec(false))) })
	try("r_gbh", func() { fmt.Println("r_gbh", fmt.Sprint(r_gbh(true)), fmt.Sprint(r_gbh(false))) })
	try("r_gbhc", func() { fmt.Println("r_gbhc", fmt.Sprint(r_gbhc(true)), fmt.Sprint(r_gbhc(false))) })
	try("r_ges", func() { fmt.Println("r_ges", fmt.Sprint(r_ges(true)), fmt.Sprint(r_ges(false))) })
	try("r_gesc", func() { fmt.Println("r_gesc", fmt.Sprint(r_gesc(true)), fmt.Sprint(r_gesc(false))) })
	try("r_gef", func() { fmt.Println("r_gef", fmt.Sprint(r_gef(true)), fmt.Sprint(r_gef(false))) })
	try("r_gefc", func() { fmt.Println("r_gefc", fmt.Sprint(r_gefc(true)), fmt.Sprint(r_gefc(false))) })
	try("r_geg", func() { fmt.Println("r_geg", fmt.Sprint(r_geg(true)), fmt.Sprint(r_geg(false))) })
	try("r_gegc", func() { fmt.Println("r_gegc", fmt.Sprint(r_gegc(true)), fmt.Sprint(r_gegc(false))) })
	try("r_gei", func() { fmt.Println("r_gei", fmt.Sprint(r_gei(true)), fmt.Sprint(r_gei(false))) })
	try("r_geic", func() { fmt.Println("r_geic", fmt.Sprint(r_geic(true)), fmt.Sprint(r_geic(false))) })
	try("r_geb", func() { fmt.Println("r_geb", fmt.Sprint(r_geb(true)), fmt.Sprint(r_geb(false))) })
	try("r_gebc", func() { fmt.Println("r_gebc", fmt.Sprint(r_gebc(true)), fmt.Sprint(r_gebc(false))) })
	try("r_gee", func() { fmt.Println("r_gee", fmt.Sprint(r_gee(true)), fmt.Sprint(r_gee(false))) })
	try("r_geec", func() { fmt.Println("r_geec", fmt.Sprint(r_geec(true)), fmt.Sprint(r_geec(false))) })
	try("r_geh", func() { fmt.Println("r_geh", fmt.Sprint(r_geh(true)), fmt.Sprint(r_geh(false))) })
	try("r_gehc", func() { fmt.Println("r_gehc", fmt.Sprint(r_gehc(true)), fmt.Sprint(r_gehc(false))) })
	try("r_ghs", func() { fmt.Println("r_ghs", fmt.Sprint(r_ghs(true)), fmt.Sprint(r_ghs(false))) })
	try("r_ghsc", func() { fmt.Println("r_ghsc", fmt.Sprint(r_ghsc(true)), fmt.Sprint(r_ghsc(false))) })
	try("r_ghf", func() { fmt.Println("r_ghf", fmt.Sprint(r_ghf(true)), fmt.Sprint(r_ghf(false))) })
	try("r_ghfc", func() { fmt.Println("r_ghfc", fmt.Sprint(r_ghfc(true)), fmt.Sprint(r_ghfc(false))) })
	try("r_ghg", func() { fmt.Println("r_ghg", fmt.Sprint(r_ghg(true)), fmt.Sprint(r_ghg(false))) })
	try("r_ghgc", func() { fmt.Println("r_ghgc", fmt.Sprint(r_ghgc(true)), fmt.Sprint(r_ghgc(false))) })
	try("r_ghi", func() { fmt.Println("r_ghi", fmt.Sprint(r_ghi(true)), fmt.Sprint(r_ghi(false))) })
	try("r_ghic", func() { fmt.Println("r_ghic", fmt.Sprint(r_ghic(true)), fmt.Sprint(r_ghic(false))) })
	try("r_ghb", func() { fmt.Println("r_ghb", fmt.Sprint(r_ghb(true)), fmt.Sprint(r_ghb(false))) })
	try("r_ghbc", func() { fmt.Println("r_ghbc", fmt.Sprint(r_ghbc(true)), fmt.Sprint(r_ghbc(false))) })
	try("r_ghe", func() { fmt.Println("r_ghe", fmt.Sprint(r_ghe(true)), fmt.Sprint(r_ghe(false))) })
	try("r_ghec", func() { fmt.Println("r_ghec", fmt.Sprint(r_ghec(true)), fmt.Sprint(r_ghec(false))) })
	try("r_ghh", func() { fmt.Println("r_ghh", fmt.Sprint(r_ghh(true)), fmt.Sprint(r_ghh(false))) })
	try("r_ghhc", func() { fmt.Println("r_ghhc", fmt.Sprint(r_ghhc(true)), fmt.Sprint(r_ghhc(false))) })
	try("r_iss", func() { fmt.Println("r_iss", fmt.Sprint(r_iss(true)), fmt.Sprint(r_iss(false))) })
	try("r_issc", func() { fmt.Println("r_issc", fmt.Sprint(r_issc(true)), fmt.Sprint(r_issc(false))) })
	try("r_isf", func() { fmt.Println("r_isf", fmt.Sprint(r_isf(true)), fmt.Sprint(r_isf(false))) })
	try("r_isfc", func() { fmt.Println("r_isfc", fmt.Sprint(r_isfc(true)), fmt.Sprint(r_isfc(false))) })
	try("r_isg", func() { fmt.Println("r_isg", fmt.Sprint(r_isg(true)), fmt.Sprint(r_isg(false))) })
	try("r_isgc", func() { fmt.Println("r_isgc", fmt.Sprint(r_isgc(true)), fmt.Sprint(r_isgc(false))) })
	try("r_isi", func() { fmt.Println("r_isi", fmt.Sprint(r_isi(true)), fmt.Sprint(r_isi(false))) })
	try("r_isic", func() { fmt.Println("r_isic", fmt.Sprint(r_isic(true)), fmt.Sprint(r_isic(false))) })
	try("r_isb", func() { fmt.Println("r_isb", fmt.Sprint(r_isb(true)), fmt.Sprint(r_isb(false))) })
	try("r_isbc", func() { fmt.Println("r_isbc", fmt.Sprint(r_isbc(true)), fmt.Sprint(r_isbc(false))) })
	try("r_ise", func() { fmt.Println("r_ise", fmt.Sprint(r_ise(true)), fmt.Sprint(r_ise(false))) })
	try("r_isec", func() { fmt.Println("r_isec", fmt.Sprint(r_isec(true)), fmt.Sprint(r_isec(false))) })
	try("r_ish", func() { fmt.Println("r_ish", fmt.Sprint(r_ish(true)), fmt.Sprint(r_ish(false))) })
	try("r_ishc", func() { fmt.Println("r_ishc", fmt.Sprint(r_ishc(true)), fmt.Sprint(r_ishc(false))) })
	try("r_ifs", func() { fmt.Println("r_ifs", fmt.Sprint(r_ifs(true)), fmt.Sprint(r_ifs(false))) })
	try("r_ifsc", func() { fmt.Println("r_ifsc", fmt.Sprint(r_ifsc(true)), fmt.Sprint(r_ifsc(false))) })
	try("r_iff", func() { fmt.Println("r_iff", fmt.Sprint(r_iff(true)), fmt.Sprint(r_iff(false))) })
	try("r_iffc", func() { fmt.Println("r_iffc", fmt.Sprint(r_iffc(true)), fmt.Sprint(r_iffc(false))) })
	try("r_ifg", func() { fmt.Println("r_ifg", fmt.Sprint(r_ifg(true)), fmt.Sprint(r_ifg(false))) })
	try("r_ifgc", func() { fmt.Println("r_ifgc", fmt.Sprint(r_ifgc(true)), fmt.Sprint(r_ifgc(false))) })
	try("r_ifi", func() { fmt.Println("r_ifi", fmt.Sprint(r_ifi(true)), fmt.Sprint(r_ifi(false))) })
	try("r_ific", func() { fmt.Println("r_ific", fmt.Sprint(r_ific(true)), fmt.Sprint(r_ific(false))) })
	try("r_ifb", func() { fmt.Println("r_ifb", fmt.Sprint(r_ifb(true)), fmt.Sprint(r_ifb(false))) })
	try("r_ifbc", func() { fmt.Println("r_ifbc", fmt.Sprint(r_ifbc(true)), fmt.Sprint(r_ifbc(false))) })
	try("r_ife", func() { fmt.Println("r_ife", fmt.Sprint(r_ife(true)), fmt.Sprint(r_ife(false))) })
	try("r_ifec", func() { fmt.Println("r_ifec", fmt.Sprint(r_ifec(true)), fmt.Sprint(r_ifec(false))) })
	try("r_ifh", func() { fmt.Println("r_ifh", fmt.Sprint(r_ifh(true)), fmt.Sprint(r_ifh(false))) })
	try("r_ifhc", func() { fmt.Println("r_ifhc", fmt.Sprint(r_ifhc(true)), fmt.Sprint(r_ifhc(false))) })
	try("r_igs", func() { fmt.Println("r_igs", fmt.Sprint(r_igs(true)), fmt.Sprint(r_igs(false))) })
	try("r_igsc", func() { fmt.Println("r_igsc", fmt.Sprint(r_igsc(true)), fmt.Sprint(r_igsc(false))) })
	try("r_igf", func() { fmt.Println("r_igf", fmt.Sprint(r_igf(true)), fmt.Sprint(r_igf(false))) })
	try("r_igfc", func() { fmt.Println("r_igfc", fmt.Sprint(r_igfc(true)), fmt.Sprint(r_igfc(false))) })
	try("r_igg", func() { fmt.Println("r_igg", fmt.Sprint(r_igg(true)), fmt.Sprint(r_igg(false))) })
	try("r_iggc", func() { fmt.Println("r_iggc", fmt.Sprint(r_iggc(true)), fmt.Sprint(r_iggc(false))) })
	try("r_igi", func() { fmt.Println("r_igi", fmt.Sprint(r_igi(true)), fmt.Sprint(r_igi(false))) })
	try("r_igic", func() { fmt.Println("r_igic", fmt.Sprint(r_igic(true)), fmt.Sprint(r_igic(false))) })
	try("r_igb", func() { fmt.Println("r_igb", fmt.Sprint(r_igb(true)), fmt.Sprint(r_igb(false))) })
	try("r_igbc", func() { fmt.Println("r_igbc", fmt.Sprint(r_igbc(true)), fmt.Sprint(r_igbc(false))) })
	try("r_ige", func() { fmt.Println("r_ige", fmt.Sprint(r_ige(true)), fmt.Sprint(r_ige(false))) })
	try("r_igec", func() { fmt.Println("r_igec", fmt.Sprint(r_igec(true)), fmt.Sprint(r_igec(false))) })
	try("r_igh", func() { fmt.Println("r_igh", fmt.Sprint(r_igh(true)), fmt.Sprint(r_igh(false))) })
	try("r_ighc", func() { fmt.Println("r_ighc", fmt.Sprint(r_ighc(true)), fmt.Sprint(r_ighc(false))) })
	try("r_iis", func() { fmt.Println("r_iis", fmt.Sprint(r_iis(true)), fmt.Sprint(r_iis(false))) })
	try("r_iisc", func() { fmt.Println("r_iisc", fmt.Sprint(r_iisc(true)), fmt.Sprint(r_iisc(false))) })
	try("r_iif", func() { fmt.Println("r_iif", fmt.Sprint(r_iif(true)), fmt.Sprint(r_iif(false))) })
	try("r_iifc", func() { fmt.Println("r_iifc", fmt.Sprint(r_iifc(true)), fmt.Sprint(r_iifc(false))) })
	try("r_iig", func() { fmt.Println("r_iig", fmt.Sprint(r_iig(true)), fmt.Sprint(r_iig(false))) })
	try("r_iigc", func() { fmt.Println("r_iigc", fmt.Sprint(r_iigc(true)), fmt.Sprint(r_iigc(false))) })
	try("r_iii", func() { fmt.Println("r_iii", fmt.Sprint(r_iii(true)), fmt.Sprint(r_iii(false))) })
	try("r_iiic", func() { fmt.Println("r_iiic", fmt.Sprint(r_iiic(true)), fmt.Sprint(r_iiic(false))) })
	try("r_iib", func() { fmt.Println("r_iib", fmt.Sprint(r_iib(true)), fmt.Sprint(r_iib(false))) })
	try("r_iibc", func() { fmt.Println("r_iibc", fmt.Sprint(r_iibc(true)), fmt.Sprint(r_iibc(false))) })
	try("r_iie", func() { fmt.Println("r_iie", fmt.Sprint(r_iie(true)), fmt.Sprint(r_iie(false))) })
	try("r_iiec", func() { fmt.Println("r_iiec", fmt.Sprint(r_iiec(true)), fmt.Sprint(r_iiec(false))) })
	try("r_iih", func() { fmt.Println("r_iih", fmt.Sprint(r_iih(true)), fmt.Sprint(r_iih(false))) })
	try("r_iihc", func() { fmt.Println("r_iihc", fmt.Sprint(r_iihc(true)), fmt.Sprint(r_iihc(false))) })
	try("r_ibs", func() { fmt.Println("r_ibs", fmt.Sprint(r_ibs(true)), fmt.Sprint(r_ibs(false))) })
	try("r_ibsc", func() { fmt.Println("r_ibsc", fmt.Sprint(r_ibsc(true)), fmt.Sprint(r_ibsc(false))) })
	try("r_ibf", func() { fmt.Println("r_ibf", fmt.Sprint(r_ibf(true)), fmt.Sprint(r_ibf(false))) })
	try("r_ibfc", func() { fmt.Println("r_ibfc", fmt.Sprint(r_ibfc(true)), fmt.Sprint(r_ibfc(false))) })
	try("r_ibg", func() { fmt.Println("r_ibg", fmt.Sprint(r_ibg(true)), fmt.Sprint(r_ibg(false))) })
	try("r_ibgc", func() { fmt.Println("r_ibgc", fmt.Sprint(r_ibgc(true)), fmt.Sprint(r_ibgc(false))) })
	try("r_ibi", func() { fmt.Println("r_ibi", fmt.Sprint(r_ibi(true)), fmt.Sprint(r_ibi(false))) })
	try("r_ibic", func() { fmt.Println("r_ibic", fmt.Sprint(r_ibic(true)), fmt.Sprint(r_ibic(false))) })
	try("r_ibb", func() { fmt.Println("r_ibb", fmt.Sprint(r_ibb(true)), fmt.Sprint(r_ibb(false))) })
	try("r_ibbc", func() { fmt.Println("r_ibbc", fmt.Sprint(r_ibbc(true)), fmt.Sprint(r_ibbc(false))) })
	try("r_ibe", func() { fmt.Println("r_ibe", fmt.Sprint(r_ibe(true)), fmt.Sprint(r_ibe(false))) })
	try("r_ibec", func() { fmt.Println("r_ibec", fmt.Sprint(r_ibec(true)), fmt.Sprint(r_ibec(false))) })
	try("r_ibh", func() { fmt.Println("r_ibh", fmt.Sprint(r_ibh(true)), fmt.Sprint(r_ibh(false))) })
	try("r_ibhc", func() { fmt.Println("r_ibhc", fmt.Sprint(r_ibhc(true)), fmt.Sprint(r_ibhc(false))) })
	try("r_ies", func() { fmt.Println("r_ies", fmt.Sprint(r_ies(true)), fmt.Sprint(r_ies(false))) })
	try("r_iesc", func() { fmt.Println("r_iesc", fmt.Sprint(r_iesc(true)), fmt.Sprint(r_iesc(false))) })
	try("r_ief", func() { fmt.Println("r_ief", fmt.Sprint(r_ief(true)), fmt.Sprint(r_ief(false))) })
	try("r_iefc", func() { fmt.Println("r_iefc", fmt.Sprint(r_iefc(true)), fmt.Sprint(r_iefc(false))) })
	try("r_ieg", func() { fmt.Println("r_ieg", fmt.Sprint(r_ieg(true)), fmt.Sprint(r_ieg(false))) })
	try("r_iegc", func() { fmt.Println("r_iegc", fmt.Sprint(r_iegc(true)), fmt.Sprint(r_iegc(false))) })
	try("r_iei", func() { fmt.Println("r_iei", fmt.Sprint(r_iei(true)), fmt.Sprint(r_iei(false))) })
	try("r_ieic", func() { fmt.Println("r_ieic", fmt.Sprint(r_ieic(true)), fmt.Sprint(r_ieic(false))) })
	try("r_ieb", func() { fmt.Println("r_ieb", fmt.Sprint(r_ieb(true)), fmt.Sprint(r_ieb(false))) })
	try("r_iebc", func() { fmt.Println("r_iebc", fmt.Sprint(r_iebc(true)), fmt.Sprint(r_iebc(false))) })
	try("r_iee", func() { fmt.Println("r_iee", fmt.Sprint(r_iee(true)), fmt.Sprint(r_iee(false))) })
	try("r_ieec", func() { fmt.Println("r_ieec", fmt.Sprint(r_ieec(true)), fmt.Sprint(r_ieec(false))) })
	try("r_ieh", func() { fmt.Println("r_ieh", fmt.Sprint(r_ieh(true)), fmt.Sprint(r_ieh(false))) })
	try("r_iehc", func() { fmt.Println("r_iehc", fmt.Sprint(r_iehc(true)), fmt.Sprint(r_iehc(false))) })
	try("r_ihs", func() { fmt.Println("r_ihs", fmt.Sprint(r_ihs(true)), fmt.Sprint(r_ihs(false))) })
	try("r_ihsc", func() { fmt.Println("r_ihsc", fmt.Sprint(r_ihsc(true)), fmt.Sprint(r_ihsc(false))) })
	try("r_ihf", func() { fmt.Println("r_ihf", fmt.Sprint(r_ihf(true)), fmt.Sprint(r_ihf(false))) })
	try("r_ihfc", func() { fmt.Println("r_ihfc", fmt.Sprint(r_ihfc(true)), fmt.Sprint(r_ihfc(false))) })
	try("r_ihg", func() { fmt.Println("r_ihg", fmt.Sprint(r_ihg(true)), fmt.Sprint(r_ihg(false))) })
	try("r_ihgc", func() { fmt.Println("r_ihgc", fmt.Sprint(r_ihgc(true)), fmt.Sprint(r_ihgc(false))) })
	try("r_ihi", func() { fmt.Println("r_ihi", fmt.Sprint(r_ihi(true)), fmt.Sprint(r_ihi(false))) })
	try("r_ihic", func() { fmt.Println("r_ihic", fmt.Sprint(r_ihic(true)), fmt.Sprint(r_ihic(false))) })
	try("r_ihb", func() { fmt.Println("r_ihb", fmt.Sprint(r_ihb(true)), fmt.Sprint(r_ihb(false))) })
	try("r_ihbc", func() { fmt.Println("r_ihbc", fmt.Sprint(r_ihbc(true)), fmt.Sprint(r_ihbc(false))) })
	try("r_ihe", func() { fmt.Println("r_ihe", fmt.Sprint(r_ihe(true)), fmt.Sprint(r_ihe(false))) })
	try("r_ihec", func() { fmt.Println("r_ihec", fmt.Sprint(r_ihec(true)), fmt.Sprint(r_ihec(false))) })
	try("r_ihh", func() { fmt.Println("r_ihh", fmt.Sprint(r_ihh(true)), fmt.Sprint(r_ihh(false))) })
	try("r_ihhc", func() { fmt.Println("r_ihhc", fmt.Sprint(r_ihhc(true)), fmt.Sprint(r_ihhc(false))) })
	try("r_bss", func() { fmt.Println("r_bss", fmt.Sprint(r_bss(true)), fmt.Sprint(r_bss(false))) })
	try("r_bssc", func() { fmt.Println("r_bssc", fmt.Sprint(r_bssc(true)), fmt.Sprint(r_bssc(false))) })
	try("r_bsf", func() { fmt.Println("r_bsf", fmt.Sprint(r_bsf(true)), fmt.Sprint(r_bsf(false))) })
	try("r_bsfc", func() { fmt.Println("r_bsfc", fmt.Sprint(r_bsfc(true)), fmt.Sprint(r_bsfc(false))) })
	try("r_bsg", func() { fmt.Println("r_bsg", fmt.Sprint(r_bsg(true)), fmt.Sprint(r_bsg(false))) })
	try("r_bsgc", func() { fmt.Println("r_bsgc", fmt.Sprint(r_bsgc(true)), fmt.Sprint(r_bsgc(false))) })
	try("r_bsi", func() { fmt.Println("r_bsi", fmt.Sprint(r_bsi(true)), fmt.Sprint(r_bsi(false))) })
	try("r_bsic", func() { fmt.Println("r_bsic", fmt.Sprint(r_bsic(true)), fmt.Sprint(r_bsic(false))) })
	try("r_bsb", func() { fmt.Println("r_bsb", fmt.Sprint(r_bsb(true)), fmt.Sprint(r_bsb(false))) })
	try("r_bsbc", func() { fmt.Println("r_bsbc", fmt.Sprint(r_bsbc(true)), fmt.Sprint(r_bsbc(false))) })
	try("r_bse", func() { fmt.Println("r_bse", fmt.Sprint(r_bse(true)), fmt.Sprint(r_bse(false))) })
	try("r_bsec", func() { fmt.Println("r_bsec", fmt.Sprint(r_bsec(true)), fmt.Sprint(r_bsec(false))) })
	try("r_bsh", func() { fmt.Println("r_bsh", fmt.Sprint(r_bsh(true)), fmt.Sprint(r_bsh(false))) })
	try("r_bshc", func() { fmt.Println("r_bshc", fmt.Sprint(r_bshc(true)), fmt.Sprint(r_bshc(false))) })
	try("r_bfs", func() { fmt.Println("r_bfs", fmt.Sprint(r_bfs(true)), fmt.Sprint(r_bfs(false))) })
	try("r_bfsc", func() { fmt.Println("r_bfsc", fmt.Sprint(r_bfsc(true)), fmt.Sprint(r_bfsc(false))) })
	try("r_bff", func() { fmt.Println("r_bff", fmt.Sprint(r_bff(true)), fmt.Sprint(r_bff(false))) })
	try("r_bffc", func() { fmt.Println("r_bffc", fmt.Sprint(r_bffc(true)), fmt.Sprint(r_bffc(false))) })
	try("r_bfg", func() { fmt.Println("r_bfg", fmt.Sprint(r_bfg(true)), fmt.Sprint(r_bfg(false))) })
	try("r_bfgc", func() { fmt.Println("r_bfgc", fmt.Sprint(r_bfgc(true)), fmt.Sprint(r_bfgc(false))) })
	try("r_bfi", func() { fmt.Println("r_bfi", fmt.Sprint(r_bfi(true)), fmt.Sprint(r_bfi(false))) })
	try("r_bfic", func() { fmt.Println("r_bfic", fmt.Sprint(r_bfic(true)), fmt.Sprint(r_bfic(false))) })
	try("r_bfb", func() { fmt.Println("r_bfb", fmt.Sprint(r_bfb(true)), fmt.Sprint(r_bfb(false))) })
	try("r_bfbc", func() { fmt.Println("r_bfbc", fmt.Sprint(r_bfbc(true)), fmt.Sprint(r_bfbc(false))) })
	try("r_bfe", func() { fmt.Println("r_bfe", fmt.Sprint(r_bfe(true)), fmt.Sprint(r_bfe(false))) })
	try("r_bfec", func() { fmt.Println("r_bfec", fmt.Sprint(r_bfec(true)), fmt.Sprint(r_bfec(false))) })
	try("r_bfh", func() { fmt.Println("r_bfh", fmt.Sprint(r_bfh(true)), fmt.Sprint(r_bfh(false))) })
	try("r_bfhc", func() { fmt.Println("r_bfhc", fmt.Sprint(r_bfhc(true)), fmt.Sprint(r_bfhc(false))) })
	try("r_bgs", func() { fmt.Println("r_bgs", fmt.Sprint(r_bgs(true)), fmt.Sprint(r_bgs(false))) })
	try("r_bgsc", func() { fmt.Println("r_bgsc", fmt.Sprint(r_bgsc(true)), fmt.Sprint(r_bgsc(false))) })
	try("r_bgf", func() { fmt.Println("r_bgf", fmt.Sprint(r_bgf(true)), fmt.Sprint(r_bgf(false))) })
	try("r_bgfc", func() { fmt.Println("r_bgfc", fmt.Sprint(r_bgfc(true)), fmt.Sprint(r_bgfc(false))) })
	try("r_bgg", func() { fmt.Println("r_bgg", fmt.Sprint(r_bgg(true)), fmt.Sprint(r_bgg(false))) })
	try("r_bggc", func() { fmt.Println("r_bggc", fmt.Sprint(r_bggc(true)), fmt.Sprint(r_bggc(false))) })
	try("r_bgi", func() { fmt.Println("r_bgi", fmt.Sprint(r_bgi(true)), fmt.Sprint(r_bgi(false))) })
	try("r_bgic", func() { fmt.Println("r_bgic", fmt.Sprint(r_bgic(true)), fmt.Sprint(r_bgic(false))) })
	try("r_bgb", func() { fmt.Println("r_bgb", fmt.Sprint(r_bgb(true)), fmt.Sprint(r_bgb(false))) })
	try("r_bgbc", func() { fmt.Println("r_bgbc", fmt.Sprint(r_bgbc(true)), fmt.Sprint(r_bgbc(false))) })
	try("r_bge", func() { fmt.Println("r_bge", fmt.Sprint(r_bge(true)), fmt.Sprint(r_bge(false))) })
	try("r_bgec", func() { fmt.Println("r_bgec", fmt.Sprint(r_bgec(true)), fmt.Sprint(r_bgec(false))) })
	try("r_bgh", func() { fmt.Println("r_bgh", fmt.Sprint(r_bgh(true)), fmt.Sprint(r_bgh(false))) })
	try("r_bghc", func() { fmt.Println("r_bghc", fmt.Sprint(r_bghc(true)), fmt.Sprint(r_bghc(false))) })
	try("r_bis", func() { fmt.Println("r_bis", fmt.Sprint(r_bis(true)), fmt.Sprint(r_bis(false))) })
	try("r_bisc", func() { fmt.Println("r_bisc", fmt.Sprint(r_bisc(true)), fmt.Sprint(r_bisc(false))) })
	try("r_bif", func() { fmt.Println("r_bif", fmt.Sprint(r_bif(true)), fmt.Sprint(r_bif(false))) })
	try("r_bifc", func() { fmt.Println("r_bifc", fmt.Sprint(r_bifc(true)), fmt.Sprint(r_bifc(false))) })
	try("r_big", func() { fmt.Println("r_big", fmt.Sprint(r_big(true)), fmt.Sprint(r_big(false))) })
	try("r_bigc", func() { fmt.Println("r_bigc", fmt.Sprint(r_bigc(true)), fmt.Sprint(r_bigc(false))) })
	try("r_bii", func() { fmt.Println("r_bii", fmt.Sprint(r_bii(true)), fmt.Sprint(r_bii(false))) })
	try("r_biic", func() { fmt.Println("r_biic", fmt.Sprint(r_biic(true)), fmt.Sprint(r_biic(false))) })
	try("r_bib", func() { fmt.Println("r_bib", fmt.Sprint(r_bib(true)), fmt.Sprint(r_bib(false))) })
	try("r_bibc", func() { fmt.Println("r_bibc", fmt.Sprint(r_bibc(true)), fmt.Sprint(r_bibc(false))) })
	try("r_bie", func() { fmt.Println("r_bie", fmt.Sprint(r_bie(true)), fmt.Sprint(r_bie(false))) })
	try("r_biec", func() { fmt.Println("r_biec", fmt.Sprint(r_biec(true)), fmt.Sprint(r_biec(false))) })
	try("r_bih", func() { fmt.Println("r_bih", fmt.Sprint(r_bih(true)), fmt.Sprint(r_bih(false))) })
	try("r_bihc", func() { fmt.Println("r_bihc", fmt.Sprint(r_bihc(true)), fmt.Sprint(r_bihc(false))) })
	try("r_bbs", func() { fmt.Println("r_bbs", fmt.Sprint(r_bbs(true)), fmt.Sprint(r_bbs(false))) })
	try("r_bbsc", func() { fmt.Println("r_bbsc", fmt.Sprint(r_bbsc(true)), fmt.Sprint(r_bbsc(false))) })
	try("r_bbf", func() { fmt.Println("r_bbf", fmt.Sprint(r_bbf(true)), fmt.Sprint(r_bbf(false))) })
	try("r_bbfc", func() { fmt.Println("r_bbfc", fmt.Sprint(r_bbfc(true)), fmt.Sprint(r_bbfc(false))) })
	try("r_bbg", func() { fmt.Println("r_bbg", fmt.Sprint(r_bbg(true)), fmt.Sprint(r_bbg(false))) })
	try("r_bbgc", func() { fmt.Println("r_bbgc", fmt.Sprint(r_bbgc(true)), fmt.Sprint(r_bbgc(false))) })
	try("r_bbi", func() { fmt.Println("r_bbi", fmt.Sprint(r_bbi(true)), fmt.Sprint(r_bbi(false))) })
	try("r_bbic", func() { fmt.Println("r_bbic", fmt.Sprint(r_bbic(true)), fmt.Sprint(r_bbic(false))) })
	try("r_bbb", func() { fmt.Println("r_bbb", fmt.Sprint(r_bbb(true)), fmt.Sprint(r_bbb(false))) })
	try("r_bbbc", func() { fmt.Println("r_bbbc", fmt.Sprint(r_bbbc(true)), fmt.Sprint(r_bbbc(false))) })
	try("r_bbe", func() { fmt.Println("r_bbe", fmt.Sprint(r_bbe(true)), fmt.Sprint(r_bbe(false))) })
	try("r_bbec", func() { fmt.Println("r_bbec", fmt.Sprint(r_bbec(true)), fmt.Sprint(r_bbec(false))) })
	try("r_bbh", func() { fmt.Println("r_bbh", fmt.Sprint(r_bbh(true)), fmt.Sprint(r_bbh(false))) })
	try("r_bbhc", func() { fmt.Println("r_bbhc", fmt.Sprint(r_bbhc(true)), fmt.Sprint(r_bbhc(false))) })
	try("r_bes", func() { fmt.Println("r_bes", fmt.Sprint(r_bes(true)), fmt.Sprint(r_bes(false))) })
	try("r_besc", func() { fmt.Println("r_besc", fmt.Sprint(r_besc(true)), fmt.Sprint(r_besc(false))) })
	try("r_bef", func() { fmt.Println("r_bef", fmt.Sprint(r_bef(true)), fmt.Sprint(r_bef(false))) })
	try("r_befc", func() { fmt.Println("r_befc", fmt.Sprint(r_befc(true)), fmt.Sprint(r_befc(false))) })
	try("r_beg", func() { fmt.Println("r_beg", fmt.Sprint(r_beg(true)), fmt.Sprint(r_beg(false))) })
	try("r_begc", func() { fmt.Println("r_begc", fmt.Sprint(r_begc(true)), fmt.Sprint(r_begc(false))) })
	try("r_bei", func() { fmt.Println("r_bei", fmt.Sprint(r_bei(true)), fmt.Sprint(r_bei(false))) })
	try("r_beic", func() { fmt.Println("r_beic", fmt.Sprint(r_beic(true)), fmt.Sprint(r_beic(false))) })
	try("r_beb", func() { fmt.Println("r_beb", fmt.Sprint(r_beb(true)), fmt.Sprint(r_beb(false))) })
	try("r_bebc", func() { fmt.Println("r_bebc", fmt.Sprint(r_bebc(true)), fmt.Sprint(r_bebc(false))) })
	try("r_bee", func() { fmt.Println("r_bee", fmt.Sprint(r_bee(true)), fmt.Sprint(r_bee(false))) })
	try("r_beec", func() { fmt.Println("r_beec", fmt.Sprint(r_beec(true)), fmt.Sprint(r_beec(false))) })
	try("r_beh", func() { fmt.Println("r_beh", fmt.Sprint(r_beh(true)), fmt.Sprint(r_beh(false))) })
	try("r_behc", func() { fmt.Println("r_behc", fmt.Sprint(r_behc(true)), fmt.Sprint(r_behc(false))) })
	try("r_bhs", func() { fmt.Println("r_bhs", fmt.Sprint(r_bhs(true)), fmt.Sprint(r_bhs(false))) })
	try("r_bhsc", func() { fmt.Println("r_bhsc", fmt.Sprint(r_bhsc(true)), fmt.Sprint(r_bhsc(false))) })
	try("r_bhf", func() { fmt.Println("r_bhf", fmt.Sprint(r_bhf(true)), fmt.Sprint(r_bhf(false))) })
	try("r_bhfc", func() { fmt.Println("r_bhfc", fmt.Sprint(r_bhfc(true)), fmt.Sprint(r_bhfc(false))) })
	try("r_bhg", func() { fmt.Println("r_bhg", fmt.Sprint(r_bhg(true)), fmt.Sprint(r_bhg(false))) })
	try("r_bhgc", func() { fmt.Println("r_bhgc", fmt.Sprint(r_bhgc(true)), fmt.Sprint(r_bhgc(false))) })
	try("r_bhi", func() { fmt.Println("r_bhi", fmt.Sprint(r_bhi(true)), fmt.Sprint(r_bhi(false))) })
	try("r_bhic", func() { fmt.Println("r_bhic", fmt.Sprint(r_bhic(true)), fmt.Sprint(r_bhic(false))) })
	try("r_bhb", func() { fmt.Println("r_bhb", fmt.Sprint(r_bhb(true)), fmt.Sprint(r_bhb(false))) })
	try("r_bhbc", func() { fmt.Println("r_bhbc", fmt.Sprint(r_bhbc(true)), fmt.Sprint(r_bhbc(false))) })
	try("r_bhe", func() { fmt.Println("r_bhe", fmt.Sprint(r_bhe(true)), fmt.Sprint(r_bhe(false))) })
	try("r_bhec", func() { fmt.Println("r_bhec", fmt.Sprint(r_bhec(true)), fmt.Sprint(r_bhec(false))) })
	try("r_bhh", func() { fmt.Println("r_bhh", fmt.Sprint(r_bhh(true)), fmt.Sprint(r_bhh(false))) })
	try("r_bhhc", func() { fmt.Println("r_bhhc", fmt.Sprint(r_bhhc(true)), fmt.Sprint(r_bhhc(false))) })
	try("r_ess", func() { fmt.Println("r_ess", fmt.Sprint(r_ess(true)), fmt.Sprint(r_ess(false))) })
	try("r_essc", func() { fmt.Println("r_essc", fmt.Sprint(r_essc(true)), fmt.Sprint(r_essc(false))) })
	try("r_esf", func() { fmt.Println("r_esf", fmt.Sprint(r_esf(true)), fmt.Sprint(r_esf(false))) })
	try("r_esfc", func() { fmt.Println("r_esfc", fmt.Sprint(r_esfc(true)), fmt.Sprint(r_esfc(false))) })
	try("r_esg", func() { fmt.Println("r_esg", fmt.Sprint(r_esg(true)), fmt.Sprint(r_esg(false))) })
	try("r_esgc", func() { fmt.Println("r_esgc", fmt.Sprint(r_esgc(true)), fmt.Sprint(r_esgc(false))) })
	try("r_esi", func() { fmt.Println("r_esi", fmt.Sprint(r_esi(true)), fmt.Sprint(r_esi(false))) })
	try("r_esic", func() { fmt.Println("r_esic", fmt.Sprint(r_esic(true)), fmt.Sprint(r_esic(false))) })
	try("r_esb", func() { fmt.Println("r_esb", fmt.Sprint(r_esb(true)), fmt.Sprint(r_esb(false))) })
	try("r_esbc", func() { fmt.Println("r_esbc", fmt.Sprint(r_esbc(true)), fmt.Sprint(r_esbc(false))) })
	try("r_ese", func() { fmt.Println("r_ese", fmt.Sprint(r_ese(true)), fmt.Sprint(r_ese(false))) })
	try("r_esec", func() { fmt.Println("r_esec", fmt.Sprint(r_esec(true)), fmt.Sprint(r_esec(false))) })
	try("r_esh", func() { fmt.Println("r_esh", fmt.Sprint(r_esh(true)), fmt.Sprint(r_esh(false))) })
	try("r_eshc", func() { fmt.Println("r_eshc", fmt.Sprint(r_eshc(true)), fmt.Sprint(r_eshc(false))) })
	try("r_efs", func() { fmt.Println("r_efs", fmt.Sprint(r_efs(true)), fmt.Sprint(r_efs(false))) })
	try("r_efsc", func() { fmt.Println("r_efsc", fmt.Sprint(r_efsc(true)), fmt.Sprint(r_efsc(false))) })
	try("r_eff", func() { fmt.Println("r_eff", fmt.Sprint(r_eff(true)), fmt.Sprint(r_eff(false))) })
	try("r_effc", func() { fmt.Println("r_effc", fmt.Sprint(r_effc(true)), fmt.Sprint(r_effc(false))) })
	try("r_efg", func() { fmt.Println("r_efg", fmt.Sprint(r_efg(true)), fmt.Sprint(r_efg(false))) })
	try("r_efgc", func() { fmt.Println("r_efgc", fmt.Sprint(r_efgc(true)), fmt.Sprint(r_efgc(false))) })
	try("r_efi", func() { fmt.Println("r_efi", fmt.Sprint(r_efi(true)), fmt.Sprint(r_efi(false))) })
	try("r_efic", func() { fmt.Println("r_efic", fmt.Sprint(r_efic(true)), fmt.Sprint(r_efic(false))) })
	try("r_efb", func() { fmt.Println("r_efb", fmt.Sprint(r_efb(true)), fmt.Sprint(r_efb(false))) })
	try("r_efbc", func() { fmt.Println("r_efbc", fmt.Sprint(r_efbc(true)), fmt.Sprint(r_efbc(false))) })
	try("r_efe", func() { fmt.Println("r_efe", fmt.Sprint(r_efe(true)), fmt.Sprint(r_efe(false))) })
	try("r_efec", func() { fmt.Println("r_efec", fmt.Sprint(r_efec(true)), fmt.Sprint(r_efec(false))) })
	try("r_efh", func() { fmt.Println("r_efh", fmt.Sprint(r_efh(true)), fmt.Sprint(r_efh(false))) })
	try("r_efhc", func() { fmt.Println("r_efhc", fmt.Sprint(r_efhc(true)), fmt.Sprint(r_efhc(false))) })
	try("r_egs", func() { fmt.Println("r_egs", fmt.Sprint(r_egs(true)), fmt.Sprint(r_egs(false))) })
	try("r_egsc", func() { fmt.Println("r_egsc", fmt.Sprint(r_egsc(true)), fmt.Sprint(r_egsc(false))) })
	try("r_egf", func() { fmt.Println("r_egf", fmt.Sprint(r_egf(true)), fmt.Sprint(r_egf(false))) })
	try("r_egfc", func() { fmt.Println("r_egfc", fmt.Sprint(r_egfc(true)), fmt.Sprint(r_egfc(false))) })
	try("r_egg", func() { fmt.Println("r_egg", fmt.Sprint(r_egg(true)), fmt.Sprint(r_egg(false))) })
	try("r_eggc", func() { fmt.Println("r_eggc", fmt.Sprint(r_eggc(true)), fmt.Sprint(r_eggc(false))) })
	try("r_egi", func() { fmt.Println("r_egi", fmt.Sprint(r_egi(true)), fmt.Sprint(r_egi(false))) })
	try("r_egic", func() { fmt.Println("r_egic", fmt.Sprint(r_egic(true)), fmt.Sprint(r_egic(false))) })
	try("r_egb", func() { fmt.Println("r_egb", fmt.Sprint(r_egb(true)), fmt.Sprint(r_egb(false))) })
	try("r_egbc", func() { fmt.Println("r_egbc", fmt.Sprint(r_egbc(true)), fmt.Sprint(r_egbc(false))) })
	try("r_ege", func() { fmt.Println("r_ege", fmt.Sprint(r_ege(true)), fmt.Sprint(r_ege(false))) })
	try("r_egec", func() { fmt.Println("r_egec", fmt.Sprint(r_egec(true)), fmt.Sprint(r_egec(false))) })
	try("r_egh", func() { fmt.Println("r_egh", fmt.Sprint(r_egh(true)), fmt.Sprint(r_egh(false))) })
	try("r_eghc", func() { fmt.Println("r_eghc", fmt.Sprint(r_eghc(true)), fmt.Sprint(r_eghc(false))) })
	try("r_eis", func() { fmt.Println("r_eis", fmt.Sprint(r_eis(true)), fmt.Sprint(r_eis(false))) })
	try("r_eisc", func() { fmt.Println("r_eisc", fmt.Sprint(r_eisc(true)), fmt.Sprint(r_eisc(false))) })
	try("r_eif", func() { fmt.Println("r_eif", fmt.Sprint(r_eif(true)), fmt.Sprint(r_eif(false))) })
	try("r_eifc", func() { fmt.Println("r_eifc", fmt.Sprint(r_eifc(true)), fmt.Sprint(r_eifc(false))) })
	try("r_eig", func() { fmt.Println("r_eig", fmt.Sprint(r_eig(true)), fmt.Sprint(r_eig(false))) })
	try("r_eigc", func() { fmt.Println("r_eigc", fmt.Sprint(r_eigc(true)), fmt.Sprint(r_eigc(false))) })
	try("r_eii", func() { fmt.Println("r_eii", fmt.Sprint(r_eii(true)), fmt.Sprint(r_eii(false))) })
	try("r_eiic", func() { fmt.Println("r_eiic", fmt.Sprint(r_eiic(true)), fmt.Sprint(r_eiic(false))) })
	try("r_eib", func() { fmt.Println("r_eib", fmt.Sprint(r_eib(true)), fmt.Sprint(r_eib(false))) })
	try("r_eibc", func() { fmt.Println("r_eibc", fmt.Sprint(r_eibc(true)), fmt.Sprint(r_eibc(false))) })
	try("r_eie", func() { fmt.Println("r_eie", fmt.Sprint(r_eie(true)), fmt.Sprint(r_eie(false))) })
	try("r_eiec", func() { fmt.Println("r_eiec", fmt.Sprint(r_eiec(true)), fmt.Sprint(r_eiec(false))) })
	try("r_eih", func() { fmt.Println("r_eih", fmt.Sprint(r_eih(true)), fmt.Sprint(r_eih(false))) })
	try("r_eihc", func() { fmt.Println("r_eihc", fmt.Sprint(r_eihc(true)), fmt.Sprint(r_eihc(false))) })
	try("r_ebs", func() { fmt.Println("r_ebs", fmt.Sprint(r_ebs(true)), fmt.Sprint(r_ebs(false))) })
	try("r_ebsc", func() { fmt.Println("r_ebsc", fmt.Sprint(r_ebsc(true)), fmt.Sprint(r_ebsc(false))) })
	try("r_ebf", func() { fmt.Println("r_ebf", fmt.Sprint(r_ebf(true)), fmt.Sprint(r_ebf(false))) })
	try("r_ebfc", func() { fmt.Println("r_ebfc", fmt.Sprint(r_ebfc(true)), fmt.Sprint(r_ebfc(false))) })
	try("r_ebg", func() { fmt.Println("r_ebg", fmt.Sprint(r_ebg(true)), fmt.Sprint(r_ebg(false))) })
	try("r_ebgc", func() { fmt.Println("r_ebgc", fmt.Sprint(r_ebgc(true)), fmt.Sprint(r_ebgc(false))) })
	try("r_ebi", func() { fmt.Println("r_ebi", fmt.Sprint(r_ebi(true)), fmt.Sprint(r_ebi(false))) })
	try("r_ebic", func() { fmt.Println("r_ebic", fmt.Sprint(r_ebic(true)), fmt.Sprint(r_ebic(false))) })
	try("r_ebb", func() { fmt.Println("r_ebb", fmt.Sprint(r_ebb(true)), fmt.Sprint(r_ebb(false))) })
	try("r_ebbc", func() { fmt.Println("r_ebbc", fmt.Sprint(r_ebbc(true)), fmt.Sprint(r_ebbc(false))) })
	try("r_ebe", func() { fmt.Println("r_ebe", fmt.Sprint(r_ebe(true)), fmt.Sprint(r_ebe(false))) })
	try("r_ebec", func() { fmt.Println("r_ebec", fmt.Sprint(r_ebec(true)), fmt.Sprint(r_ebec(false))) })
	try("r_ebh", func() { fmt.Println("r_ebh", fmt.Sprint(r_ebh(true)), fmt.Sprint(r_ebh(false))) })
	try("r_ebhc", func() { fmt.Println("r_ebhc", fmt.Sprint(r_ebhc(true)), fmt.Sprint(r_ebhc(false))) })
	try("r_ees", func() { fmt.Println("r_ees", fmt.Sprint(r_ees(true)), fmt.Sprint(r_ees(false))) })
	try("r_eesc", func() { fmt.Println("r_eesc", fmt.Sprint(r_eesc(true)), fmt.Sprint(r_eesc(false))) })
	try("r_eef", func() { fmt.Println("r_eef", fmt.Sprint(r_eef(true)), fmt.Sprint(r_eef(false))) })
	try("r_eefc", func() { fmt.Println("r_eefc", fmt.Sprint(r_eefc(true)), fmt.Sprint(r_eefc(false))) })
	try("r_eeg", func() { fmt.Println("r_eeg", fmt.Sprint(r_eeg(true)), fmt.Sprint(r_eeg(false))) })
	try("r_eegc", func() { fmt.Println("r_eegc", fmt.Sprint(r_eegc(true)), fmt.Sprint(r_eegc(false))) })
	try("r_eei", func() { fmt.Println("r_eei", fmt.Sprint(r_eei(true)), fmt.Sprint(r_eei(false))) })
	try("r_eeic", func() { fmt.Println("r_eeic", fmt.Sprint(r_eeic(true)), fmt.Sprint(r_eeic(false))) })
	try("r_eeb", func() { fmt.Println("r_eeb", fmt.Sprint(r_eeb(true)), fmt.Sprint(r_eeb(false))) })
	try("r_eebc", func() { fmt.Println("r_eebc", fmt.Sprint(r_eebc(true)), fmt.Sprint(r_eebc(false))) })
	try("r_eee", func() { fmt.Println("r_eee", fmt.Sprint(r_eee(true)), fmt.Sprint(r_eee(false))) })
	try("r_eeec", func() { fmt.Println("r_eeec", fmt.Sprint(r_eeec(true)), fmt.Sprint(r_eeec(false))) })
	try("r_eeh", func() { fmt.Println("r_eeh", fmt.Sprint(r_eeh(true)), fmt.Sprint(r_eeh(false))) })
	try("r_eehc", func() { fmt.Println("r_eehc", fmt.Sprint(r_eehc(true)), fmt.Sprint(r_eehc(false))) })
	try("r_ehs", func() { fmt.Println("r_ehs", fmt.Sprint(r_ehs(true)), fmt.Sprint(r_ehs(false))) })
	try("r_ehsc", func() { fmt.Println("r_ehsc", fmt.Sprint(r_ehsc(true)), fmt.Sprint(r_ehsc(false))) })
	try("r_ehf", func() { fmt.Println("r_ehf", fmt.Sprint(r_ehf(true)), fmt.Sprint(r_ehf(false))) })
	try("r_ehfc", func() { fmt.Println("r_ehfc", fmt.Sprint(r_ehfc(true)), fmt.Sprint(r_ehfc(false))) })
	try("r_ehg", func() { fmt.Println("r_ehg", fmt.Sprint(r_ehg(true)), fmt.Sprint(r_ehg(false))) })
	try("r_ehgc", func() { fmt.Println("r_ehgc", fmt.Sprint(r_ehgc(true)), fmt.Sprint(r_ehgc(false))) })
	try("r_ehi", func() { fmt.Println("r_ehi", fmt.Sprint(r_ehi(true)), fmt.Sprint(r_ehi(false))) })
	try("r_ehic", func() { fmt.Println("r_ehic", fmt.Sprint(r_ehic(true)), fmt.Sprint(r_ehic(false))) })
	try("r_ehb", func() { fmt.Println("r_ehb", fmt.Sprint(r_ehb(true)), fmt.Sprint(r_ehb(false))) })
	try("r_ehbc", func() { fmt.Println("r_ehbc", fmt.Sprint(r_ehbc(true)), fmt.Sprint(r_ehbc(false))) })
	try("r_ehe", func() { fmt.Println("r_ehe", fmt.Sprint(r_ehe(true)), fmt.Sprint(r_ehe(false))) })
	try("r_ehec", func() { fmt.Println("r_ehec", fmt.Sprint(r_ehec(true)), fmt.Sprint(r_ehec(false))) })
	try("r_ehh", func() { fmt.Println("r_ehh", fmt.Sprint(r_ehh(true)), fmt.Sprint(r_ehh(false))) })
	try("r_ehhc", func() { fmt.Println("r_ehhc", fmt.Sprint(r_ehhc(true)), fmt.Sprint(r_ehhc(false))) })
	try("r_hss", func() { fmt.Println("r_hss", fmt.Sprint(r_hss(true)), fmt.Sprint(r_hss(false))) })
	try("r_hssc", func() { fmt.Println("r_hssc", fmt.Sprint(r_hssc(true)), fmt.Sprint(r_hssc(false))) })
	try("r_hsf", func() { fmt.Println("r_hsf", fmt.Sprint(r_hsf(true)), fmt.Sprint(r_hsf(false))) })
	try("r_hsfc", func() { fmt.Println("r_hsfc", fmt.Sprint(r_hsfc(true)), fmt.Sprint(r_hsfc(false))) })
	try("r_hsg", func() { fmt.Println("r_hsg", fmt.Sprint(r_hsg(true)), fmt.Sprint(r_hsg(false))) })
	try("r_hsgc", func() { fmt.Println("r_hsgc", fmt.Sprint(r_hsgc(true)), fmt.Sprint(r_hsgc(false))) })
	try("r_hsi", func() { fmt.Println("r_hsi", fmt.Sprint(r_hsi(true)), fmt.Sprint(r_hsi(false))) })
	try("r_hsic", func() { fmt.Println("r_hsic", fmt.Sprint(r_hsic(true)), fmt.Sprint(r_hsic(false))) })
	try("r_hsb", func() { fmt.Println("r_hsb", fmt.Sprint(r_hsb(true)), fmt.Sprint(r_hsb(false))) })
	try("r_hsbc", func() { fmt.Println("r_hsbc", fmt.Sprint(r_hsbc(true)), fmt.Sprint(r_hsbc(false))) })
	try("r_hse", func() { fmt.Println("r_hse", fmt.Sprint(r_hse(true)), fmt.Sprint(r_hse(false))) })
	try("r_hsec", func() { fmt.Println("r_hsec", fmt.Sprint(r_hsec(true)), fmt.Sprint(r_hsec(false))) })
	try("r_hsh", func() { fmt.Println("r_hsh", fmt.Sprint(r_hsh(true)), fmt.Sprint(r_hsh(false))) })
	try("r_hshc", func() { fmt.Println("r_hshc", fmt.Sprint(r_hshc(true)), fmt.Sprint(r_hshc(false))) })
	try("r_hfs", func() { fmt.Println("r_hfs", fmt.Sprint(r_hfs(true)), fmt.Sprint(r_hfs(false))) })
	try("r_hfsc", func() { fmt.Println("r_hfsc", fmt.Sprint(r_hfsc(true)), fmt.Sprint(r_hfsc(false))) })
	try("r_hff", func() { fmt.Println("r_hff", fmt.Sprint(r_hff(true)), fmt.Sprint(r_hff(false))) })
	try("r_hffc", func() { fmt.Println("r_hffc", fmt.Sprint(r_hffc(true)), fmt.Sprint(r_hffc(false))) })
	try("r_hfg", func() { fmt.Println("r_hfg", fmt.Sprint(r_hfg(true)), fmt.Sprint(r_hfg(false))) })
	try("r_hfgc", func() { fmt.Println("r_hfgc", fmt.Sprint(r_hfgc(true)), fmt.Sprint(r_hfgc(false))) })
	try("r_hfi", func() { fmt.Println("r_hfi", fmt.Sprint(r_hfi(true)), fmt.Sprint(r_hfi(false))) })
	try("r_hfic", func() { fmt.Println("r_hfic", fmt.Sprint(r_hfic(true)), fmt.Sprint(r_hfic(false))) })
	try("r_hfb", func() { fmt.Println("r_hfb", fmt.Sprint(r_hfb(true)), fmt.Sprint(r_hfb(false))) })
	try("r_hfbc", func() { fmt.Println("r_hfbc", fmt.Sprint(r_hfbc(true)), fmt.Sprint(r_hfbc(false))) })
	try("r_hfe", func() { fmt.Println("r_hfe", fmt.Sprint(r_hfe(true)), fmt.Sprint(r_hfe(false))) })
	try("r_hfec", func() { fmt.Println("r_hfec", fmt.Sprint(r_hfec(true)), fmt.Sprint(r_hfec(false))) })
	try("r_hfh", func() { fmt.Println("r_hfh", fmt.Sprint(r_hfh(true)), fmt.Sprint(r_hfh(false))) })
	try("r_hfhc", func() { fmt.Println("r_hfhc", fmt.Sprint(r_hfhc(true)), fmt.Sprint(r_hfhc(false))) })
	try("r_hgs", func() { fmt.Println("r_hgs", fmt.Sprint(r_hgs(true)), fmt.Sprint(r_hgs(false))) })
	try("r_hgsc", func() { fmt.Println("r_hgsc", fmt.Sprint(r_hgsc(true)), fmt.Sprint(r_hgsc(false))) })
	try("r_hgf", func() { fmt.Println("r_hgf", fmt.Sprint(r_hgf(true)), fmt.Sprint(r_hgf(false))) })
	try("r_hgfc", func() { fmt.Println("r_hgfc", fmt.Sprint(r_hgfc(true)), fmt.Sprint(r_hgfc(false))) })
	try("r_hgg", func() { fmt.Println("r_hgg", fmt.Sprint(r_hgg(true)), fmt.Sprint(r_hgg(false))) })
	try("r_hggc", func() { fmt.Println("r_hggc", fmt.Sprint(r_hggc(true)), fmt.Sprint(r_hggc(false))) })
	try("r_hgi", func() { fmt.Println("r_hgi", fmt.Sprint(r_hgi(true)), fmt.Sprint(r_hgi(false))) })
	try("r_hgic", func() { fmt.Println("r_hgic", fmt.Sprint(r_hgic(true)), fmt.Sprint(r_hgic(false))) })
	try("r_hgb", func() { fmt.Println("r_hgb", fmt.Sprint(r_hgb(true)), fmt.Sprint(r_hgb(false))) })
	try("r_hgbc", func() { fmt.Println("r_hgbc", fmt.Sprint(r_hgbc(true)), fmt.Sprint(r_hgbc(false))) })
	try("r_hge", func() { fmt.Println("r_hge", fmt.Sprint(r_hge(true)), fmt.Sprint(r_hge(false))) })
	try("r_hgec", func() { fmt.Println("r_hgec", fmt.Sprint(r_hgec(true)), fmt.Sprint(r_hgec(false))) })
	try("r_hgh", func() { fmt.Println("r_hgh", fmt.Sprint(r_hgh(true)), fmt.Sprint(r_hgh(false))) })
	try("r_hghc", func() { fmt.Println("r_hghc", fmt.Sprint(r_hghc(true)), fmt.Sprint(r_hghc(false))) })
	try("r_his", func() { fmt.Println("r_his", fmt.Sprint(r_his(true)), fmt.Sprint(r_his(false))) })
	try("r_hisc", func() { fmt.Println("r_hisc", fmt.Sprint(r_hisc(true)), fmt.Sprint(r_hisc(false))) })
	try("r_hif", func() { fmt.Println("r_hif", fmt.Sprint(r_hif(true)), fmt.Sprint(r_hif(false))) })
	try("r_hifc", func() { fmt.Println("r_hifc", fmt.Sprint(r_hifc(true)), fmt.Sprint(r_hifc(false))) })
	try("r_hig", func() { fmt.Println("r_hig", fmt.Sprint(r_hig(true)), fmt.Sprint(r_hig(false))) })
	try("r_higc", func() { fmt.Println("r_higc", fmt.Sprint(r_higc(true)), fmt.Sprint(r_higc(false))) })
	try("r_hii", func() { fmt.Println("r_hii", fmt.Sprint(r_hii(true)), fmt.Sprint(r_hii(false))) })
	try("r_hiic", func() { fmt.Println("r_hiic", fmt.Sprint(r_hiic(true)), fmt.Sprint(r_hiic(false))) })
	try("r_hib", func() { fmt.Println("r_hib", fmt.Sprint(r_hib(true)), fmt.Sprint(r_hib(false))) })
	try("r_hibc", func() { fmt.Println("r_hibc", fmt.Sprint(r_hibc(true)), fmt.Sprint(r_hibc(false))) })
	try("r_hie", func() { fmt.Println("r_hie", fmt.Sprint(r_hie(true)), fmt.Sprint(r_hie(false))) })
	try("r_hiec", func() { fmt.Println("r_hiec", fmt.Sprint(r_hiec(true)), fmt.Sprint(r_hiec(false))) })
	try("r_hih", func() { fmt.Println("r_hih", fmt.Sprint(r_hih(true)), fmt.Sprint(r_hih(false))) })
	try("r_hihc", func() { fmt.Println("r_hihc", fmt.Sprint(r_hihc(true)), fmt.Sprint(r_hihc(false))) })
	try("r_hbs", func() { fmt.Println("r_hbs", fmt.Sprint(r_hbs(true)), fmt.Sprint(r_hbs(false))) })
	try("r_hbsc", func() { fmt.Println("r_hbsc", fmt.Sprint(r_hbsc(true)), fmt.Sprint(r_hbsc(false))) })
	try("r_hbf", func() { fmt.Println("r_hbf", fmt.Sprint(r_hbf(true)), fmt.Sprint(r_hbf(false))) })
	try("r_hbfc", func() { fmt.Println("r_hbfc", fmt.Sprint(r_hbfc(true)), fmt.Sprint(r_hbfc(false))) })
	try("r_hbg", func() { fmt.Println("r_hbg", fmt.Sprint(r_hbg(true)), fmt.Sprint(r_hbg(false))) })
	try("r_hbgc", func() { fmt.Println("r_hbgc", fmt.Sprint(r_hbgc(true)), fmt.Sprint(r_hbgc(false))) })
	try("r_hbi", func() { fmt.Println("r_hbi", fmt.Sprint(r_hbi(true)), fmt.Sprint(r_hbi(false))) })
	try("r_hbic", func() { fmt.Println("r_hbic", fmt.Sprint(r_hbic(true)), fmt.Sprint(r_hbic(false))) })
	try("r_hbb", func() { fmt.Println("r_hbb", fmt.Sprint(r_hbb(true)), fmt.Sprint(r_hbb(false))) })
	try("r_hbbc", func() { fmt.Println("r_hbbc", fmt.Sprint(r_hbbc(true)), fmt.Sprint(r_hbbc(false))) })
	try("r_hbe", func() { fmt.Println("r_hbe", fmt.Sprint(r_hbe(true)), fmt.Sprint(r_hbe(false))) })
	try("r_hbec", func() { fmt.Println("r_hbec", fmt.Sprint(r_hbec(true)), fmt.Sprint(r_hbec(false))) })
	try("r_hbh", func() { fmt.Println("r_hbh", fmt.Sprint(r_hbh(true)), fmt.Sprint(r_hbh(false))) })
	try("r_hbhc", func() { fmt.Println("r_hbhc", fmt.Sprint(r_hbhc(true)), fmt.Sprint(r_hbhc(false))) })
	try("r_hes", func() { fmt.Println("r_hes", fmt.Sprint(r_hes(true)), fmt.Sprint(r_hes(false))) })
	try("r_hesc", func() { fmt.Println("r_hesc", fmt.Sprint(r_hesc(true)), fmt.Sprint(r_hesc(false))) })
	try("r_hef", func() { fmt.Println("r_hef", fmt.Sprint(r_hef(true)), fmt.Sprint(r_hef(false))) })
	try("r_hefc", func() { fmt.Println("r_hefc", fmt.Sprint(r_hefc(true)), fmt.Sprint(r_hefc(false))) })
	try("r_heg", func() { fmt.Println("r_heg", fmt.Sprint(r_heg(true)), fmt.Sprint(r_heg(false))) })
	try("r_hegc", func() { fmt.Println("r_hegc", fmt.Sprint(r_hegc(true)), fmt.Sprint(r_hegc(false))) })
	try("r_hei", func() { fmt.Println("r_hei", fmt.Sprint(r_hei(true)), fmt.Sprint(r_hei(false))) })
	try("r_heic", func() { fmt.Println("r_heic", fmt.Sprint(r_heic(true)), fmt.Sprint(r_heic(false))) })
	try("r_heb", func() { fmt.Println("r_heb", fmt.Sprint(r_heb(true)), fmt.Sprint(r_heb(false))) })
	try("r_hebc", func() { fmt.Println("r_hebc", fmt.Sprint(r_hebc(true)), fmt.Sprint(r_hebc(false))) })
	try("r_hee", func() { fmt.Println("r_hee", fmt.Sprint(r_hee(true)), fmt.Sprint(r_hee(false))) })
	try("r_heec", func() { fmt.Println("r_heec", fmt.Sprint(r_heec(true)), fmt.Sprint(r_heec(false))) })
	try("r_heh", func() { fmt.Println("r_heh", fmt.Sprint(r_heh(true)), fmt.Sprint(r_heh(false))) })
	try("r_hehc", func() { fmt.Println("r_hehc", fmt.Sprint(r_hehc(true)), fmt.Sprint(r_hehc(false))) })
	try("r_hhs", func() { fmt.Println("r_hhs", fmt.Sprint(r_hhs(true)), fmt.Sprint(r_hhs(false))) })
	try("r_hhsc", func() { fmt.Println("r_hhsc", fmt.Sprint(r_hhsc(true)), fmt.Sprint(r_hhsc(false))) })
	try("r_hhf", func() { fmt.Println("r_hhf", fmt.Sprint(r_hhf(true)), fmt.Sprint(r_hhf(false))) })
	try("r_hhfc", func() { fmt.Println("r_hhfc", fmt.Sprint(r_hhfc(true)), fmt.Sprint(r_hhfc(false))) })
	try("r_hhg", func() { fmt.Println("r_hhg", fmt.Sprint(r_hhg(true)), fmt.Sprint(r_hhg(false))) })
	try("r_hhgc", func() { fmt.Println("r_hhgc", fmt.Sprint(r_hhgc(true)), fmt.Sprint(r_hhgc(false))) })
	try("r_hhi", func() { fmt.Println("r_hhi", fmt.Sprint(r_hhi(true)), fmt.Sprint(r_hhi(false))) })
	try("r_hhic", func() { fmt.Println("r_hhic", fmt.Sprint(r_hhic(true)), fmt.Sprint(r_hhic(false))) })
	try("r_hhb", func() { fmt.Println("r_hhb", fmt.Sprint(r_hhb(true)), fmt.Sprint(r_hhb(false))) })
	try("r_hhbc", func() { fmt.Println("r_hhbc", fmt.Sprint(r_hhbc(true)), fmt.Sprint(r_hhbc(false))) })
	try("r_hhe", func() { fmt.Println("r_hhe", fmt.Sprint(r_hhe(true)), fmt.Sprint(r_hhe(false))) })
	try("r_hhec", func() { fmt.Println("r_hhec", fmt.Sprint(r_hhec(true)), fmt.Sprint(r_hhec(false))) })
	try("r_hhh", func() { fmt.Println("r_hhh", fmt.Sprint(r_hhh(true)), fmt.Sprint(r_hhh(false))) })
	try("r_hhhc", func() { fmt.Println("r_hhhc", fmt.Sprint(r_hhhc(true)), fmt.Sprint(r_hhhc(false))) })
	try("r_ssfe", func() { fmt.Println("r_ssfe", fmt.Sprint(r_ssfe(true)), fmt.Sprint(r_ssfe(false))) })
	try("r_ssfec", func() { fmt.Println("r_ssfec", fmt.Sprint(r_ssfec(true)), fmt.Sprint(r_ssfec(false))) })
	try("r_ssge", func() { fmt.Println("r_ssge", fmt.Sprint(r_ssge(true)), fmt.Sprint(r_ssge(false))) })
	try("r_ssgec", func() { fmt.Println("r_ssgec", fmt.Sprint(r_ssgec(true)), fmt.Sprint(r_ssgec(false))) })
	try("r_sfse", func() { fmt.Println("r_sfse", fmt.Sprint(r_sfse(true)), fmt.Sprint(r_sfse(false))) })
	try("r_sfsec", func() { fmt.Println("r_sfsec", fmt.Sprint(r_sfsec(true)), fmt.Sprint(r_sfsec(false))) })
	try("r_sffe", func() { fmt.Println("r_sffe", fmt.Sprint(r_sffe(true)), fmt.Sprint(r_sffe(false))) })
	try("r_sffec", func() { fmt.Println("r_sffec", fmt.Sprint(r_sffec(true)), fmt.Sprint(r_sffec(false))) })
	try("r_sfge", func() { fmt.Println("r_sfge", fmt.Sprint(r_sfge(true)), fmt.Sprint(r_sfge(false))) })
	try("r_sfgec", func() { fmt.Println("r_sfgec", fmt.Sprint(r_sfgec(true)), fmt.Sprint(r_sfgec(false))) })
	try("r_sfie", func() { fmt.Println("r_sfie", fmt.Sprint(r_sfie(true)), fmt.Sprint(r_sfie(false))) })
	try("r_sfiec", func() { fmt.Println("r_sfiec", fmt.Sprint(r_sfiec(true)), fmt.Sprint(r_sfiec(false))) })
	try("r_sfbe", func() { fmt.Println("r_sfbe", fmt.Sprint(r_sfbe(true)), fmt.Sprint(r_sfbe(false))) })
	try("r_sfbec", func() { fmt.Println("r_sfbec", fmt.Sprint(r_sfbec(true)), fmt.Sprint(r_sfbec(false))) })
	try("r_sfee", func() { fmt.Println("r_sfee", fmt.Sprint(r_sfee(true)), fmt.Sprint(r_sfee(false))) })
	try("r_sfeec", func() { fmt.Println("r_sfeec", fmt.Sprint(r_sfeec(true)), fmt.Sprint(r_sfeec(false))) })
	try("r_sfhe", func() { fmt.Println("r_sfhe", fmt.Sprint(r_sfhe(true)), fmt.Sprint(r_sfhe(false))) })
	try("r_sfhec", func() { fmt.Println("r_sfhec", fmt.Sprint(r_sfhec(true)), fmt.Sprint(r_sfhec(false))) })
	try("r_sgse", func() { fmt.Println("r_sgse", fmt.Sprint(r_sgse(true)), fmt.Sprint(r_sgse(false))) })
	try("r_sgsec", func() { fmt.Println("r_sgsec", fmt.Sprint(r_sgsec(true)), fmt.Sprint(r_sgsec(false))) })
	try("r_sgfe", func() { fmt.Println("r_sgfe", fmt.Sprint(r_sgfe(true)), fmt.Sprint(r_sgfe(false))) })
	try("r_sgfec", func() { fmt.Println("r_sgfec", fmt.Sprint(r_sgfec(true)), fmt.Sprint(r_sgfec(false))) })
	try("r_sgge", func() { fmt.Println("r_sgge", fmt.Sprint(r_sgge(true)), fmt.Sprint(r_sgge(false))) })
	try("r_sggec", func() { fmt.Println("r_sggec", fmt.Sprint(r_sggec(true)), fmt.Sprint(r_sggec(false))) })
	try("r_sgie", func() { fmt.Println("r_sgie", fmt.Sprint(r_sgie(true)), fmt.Sprint(r_sgie(false))) })
	try("r_sgiec", func() { fmt.Println("r_sgiec", fmt.Sprint(r_sgiec(true)), fmt.Sprint(r_sgiec(false))) })
	try("r_sgbe", func() { fmt.Println("r_sgbe", fmt.Sprint(r_sgbe(true)), fmt.Sprint(r_sgbe(false))) })
	try("r_sgbec", func() { fmt.Println("r_sgbec", fmt.Sprint(r_sgbec(true)), fmt.Sprint(r_sgbec(false))) })
	try("r_sgee", func() { fmt.Println("r_sgee", fmt.Sprint(r_sgee(true)), fmt.Sprint(r_sgee(false))) })
	try("r_sgeec", func() { fmt.Println("r_sgeec", fmt.Sprint(r_sgeec(true)), fmt.Sprint(r_sgeec(false))) })
	try("r_sghe", func() { fmt.Println("r_sghe", fmt.Sprint(r_sghe(true)), fmt.Sprint(r_sghe(false))) })
	try("r_sghec", func() { fmt.Println("r_sghec", fmt.Sprint(r_sghec(true)), fmt.Sprint(r_sghec(false))) })
	try("r_sife", func() { fmt.Println("r_sife", fmt.Sprint(r_sife(true)), fmt.Sprint(r_sife(false))) })
	try("r_sifec", func() { fmt.Println("r_sifec", fmt.Sprint(r_sifec(true)), fmt.Sprint(r_sifec(false))) })
	try("r_sige", func() { fmt.Println("r_sige", fmt.Sprint(r_sige(true)), fmt.Sprint(r_sige(false))) })
	try("r_sigec", func() { fmt.Println("r_sigec", fmt.Sprint(r_sigec(true)), fmt.Sprint(r_sigec(false))) })
	try("r_sbfe", func() { fmt.Println("r_sbfe", fmt.Sprint(r_sbfe(true)), fmt.Sprint(r_sbfe(false))) })
	try("r_sbfec", func() { fmt.Println("r_sbfec", fmt.Sprint(r_sbfec(true)), fmt.Sprint(r_sbfec(false))) })
	try("r_sbge", func() { fmt.Println("r_sbge", fmt.Sprint(r_sbge(true)), fmt.Sprint(r_sbge(false))) })
	try("r_sbgec", func() { fmt.Println("r_sbgec", fmt.Sprint(r_sbgec(true)), fmt.Sprint(r_sbgec(false))) })
	try("r_sefe", func() { fmt.Println("r_sefe", fmt.Sprint(r_sefe(true)), fmt.Sprint(r_sefe(false))) })
	try("r_sefec", func() { fmt.Println("r_sefec", fmt.Sprint(r_sefec(true)), fmt.Sprint(r_sefec(false))) })
	try("r_sege", func() { fmt.Println("r_sege", fmt.Sprint(r_sege(true)), fmt.Sprint(r_sege(false))) })
	try("r_segec", func() { fmt.Println("r_segec", fmt.Sprint(r_segec(true)), fmt.Sprint(r_segec(false))) })
	try("r_shfe", func() { fmt.Println("r_shfe", fmt.Sprint(r_shfe(true)), fmt.Sprint(r_shfe(false))) })
	try("r_shfec", func() { fmt.Println("r_shfec", fmt.Sprint(r_shfec(true)), fmt.Sprint(r_shfec(false))) })
	try("r_shge", func() { fmt.Println("r_shge", fmt.Sprint(r_shge(true)), fmt.Sprint(r_shge(false))) })
	try("r_shgec", func() { fmt.Println("r_shgec", fmt.Sprint(r_shgec(true)), fmt.Sprint(r_shgec(false))) })
	try("r_fsse", func() { fmt.Println("r_fsse", fmt.Sprint(r_fsse(true)), fmt.Sprint(r_fsse(false))) })
	try("r_fssec", func() { fmt.Println("r_fssec", fmt.Sprint(r_fssec(true)), fmt.Sprint(r_fssec(false))) })
	try("r_fsfe", func() { fmt.Println("r_fsfe", fmt.Sprint(r_fsfe(true)), fmt.Sprint(r_fsfe(false))) })
	try("r_fsfec", func() { fmt.Println("r_fsfec", fmt.Sprint(r_fsfec(true)), fmt.Sprint(r_fsfec(false))) })
	try("r_fsge", func() { fmt.Println("r_fsge", fmt.Sprint(r_fsge(true)), fmt.Sprint(r_fsge(false))) })
	try("r_fsgec", func() { fmt.Println("r_fsgec", fmt.Sprint(r_fsgec(true)), fmt.Sprint(r_fsgec(false))) })
	try("r_fsie", func() { fmt.Println("r_fsie", fmt.Sprint(r_fsie(true)), fmt.Sprint(r_fsie(false))) })
	try("r_fsiec", func() { fmt.Println("r_fsiec", fmt.Sprint(r_fsiec(true)), fmt.Sprint(r_fsiec(false))) })
	try("r_fsbe", func() { fmt.Println("r_fsbe", fmt.Sprint(r_fsbe(true)), fmt.Sprint(r_fsbe(false))) })
	try("r_fsbec", func() { fmt.Println("r_fsbec", fmt.Sprint(r_fsbec(true)), fmt.Sprint(r_fsbec(false))) })
	try("r_fsee", func() { fmt.Println("r_fsee", fmt.Sprint(r_fsee(true)), fmt.Sprint(r_fsee(false))) })
	try("r_fseec", func() { fmt.Println("r_fseec", fmt.Sprint(r_fseec(true)), fmt.Sprint(r_fseec(false))) })
	try("r_fshe", func() { fmt.Println("r_fshe", fmt.Sprint(r_fshe(true)), fmt.Sprint(r_fshe(false))) })
	try("r_fshec", func() { fmt.Println("r_fshec", fmt.Sprint(r_fshec(true)), fmt.Sprint(r_fshec(false))) })
	try("r_ffse", func() { fmt.Println("r_ffse", fmt.Sprint(r_ffse(true)), fmt.Sprint(r_ffse(false))) })
	try("r_ffsec", func() { fmt.Println("r_ffsec", fmt.Sprint(r_ffsec(true)), fmt.Sprint(r_ffsec(false))) })
	try("r_fffe", func() { fmt.Println("r_fffe", fmt.Sprint(r_fffe(true)), fmt.Sprint(r_fffe(false))) })
	try("r_fffec", func() { fmt.Println("r_fffec", fmt.Sprint(r_fffec(true)), fmt.Sprint(r_fffec(false))) })
	try("r_ffge", func() { fmt.Println("r_ffge", fmt.Sprint(r_ffge(true)), fmt.Sprint(r_ffge(false))) })
	try("r_ffgec", func() { fmt.Println("r_ffgec", fmt.Sprint(r_ffgec(true)), fmt.Sprint(r_ffgec(false))) })
	try("r_ffie", func() { fmt.Println("r_ffie", fmt.Sprint(r_ffie(true)), fmt.Sprint(r_ffie(false))) })
	try("r_ffiec", func() { fmt.Println("r_ffiec", fmt.Sprint(r_ffiec(true)), fmt.Sprint(r_ffiec(false))) })
	try("r_ffbe", func() { fmt.Println("r_ffbe", fmt.Sprint(r_ffbe(true)), fmt.Sprint(r_ffbe(false))) })
	try("r_ffbec", func() { fmt.Println("r_ffbec", fmt.Sprint(r_ffbec(true)), fmt.Sprint(r_ffbec(false))) })
	try("r_ffee", func() { fmt.Println("r_ffee", fmt.Sprint(r_ffee(true)), fmt.Sprint(r_ffee(false))) })
	try("r_ffeec", func() { fmt.Println("r_ffeec", fmt.Sprint(r_ffeec(true)), fmt.Sprint(r_ffeec(false))) })
	try("r_ffhe", func() { fmt.Println("r_ffhe", fmt.Sprint(r_ffhe(true)), fmt.Sprint(r_ffhe(false))) })
	try("r_ffhec", func() { fmt.Println("r_ffhec", fmt.Sprint(r_ffhec(true)), fmt.Sprint(r_ffhec(false))) })
	try("r_fgse", func() { fmt.Println("r_fgse", fmt.Sprint(r_fgse(true)), fmt.Sprint(r_fgse(false))) })
	try("r_fgsec", func() { fmt.Println("r_fgsec", fmt.Sprint(r_fgsec(true)), fmt.Sprint(r_fgsec(false))) })
	try("r_fgfe", func() { fmt.Println("r_fgfe", fmt.Sprint(r_fgfe(true)), fmt.Sprint(r_fgfe(false))) })
	try("r_fgfec", func() { fmt.Println("r_fgfec", fmt.Sprint(r_fgfec(true)), fmt.Sprint(r_fgfec(false))) })
	try("r_fgge", func() { fmt.Println("r_fgge", fmt.Sprint(r_fgge(true)), fmt.Sprint(r_fgge(false))) })
	try("r_fggec", func() { fmt.Println("r_fggec", fmt.Sprint(r_fggec(true)), fmt.Sprint(r_fggec(false))) })
	try("r_fgie", func() { fmt.Println("r_fgie", fmt.Sprint(r_fgie(true)), fmt.Sprint(r_fgie(false))) })
	try("r_fgiec", func() { fmt.Println("r_fgiec", fmt.Sprint(r_fgiec(true)), fmt.Sprint(r_fgiec(false))) })
	try("r_fgbe", func() { fmt.Println("r_fgbe", fmt.Sprint(r_fgbe(true)), fmt.Sprint(r_fgbe(false))) })
	try("r_fgbec", func() { fmt.Println("r_fgbec", fmt.Sprint(r_fgbec(true)), fmt.Sprint(r_fgbec(false))) })
	try("r_fgee", func() { fmt.Println("r_fgee", fmt.Sprint(r_fgee(true)), fmt.Sprint(r_fgee(false))) })
	try("r_fgeec", func() { fmt.Println("r_fgeec", fmt.Sprint(r_fgeec(true)), fmt.Sprint(r_fgeec(false))) })
	try("r_fghe", func() { fmt.Println("r_fghe", fmt.Sprint(r_fghe(true)), fmt.Sprint(r_fghe(false))) })
	try("r_fghec", func() { fmt.Println("r_fghec", fmt.Sprint(r_fghec(true)), fmt.Sprint(r_fghec(false))) })
	try("r_fise", func() { fmt.Println("r_fise", fmt.Sprint(r_fise(true)), fmt.Sprint(r_fise(false))) })
	try("r_fisec", func() { fmt.Println("r_fisec", fmt.Sprint(r_fisec(true)), fmt.Sprint(r_fisec(false))) })
	try("r_fife", func() { fmt.Println("r_fife", fmt.Sprint(r_fife(true)), fmt.Sprint(r_fife(false))) })
	try("r_fifec", func() { fmt.Println("r_fifec", fmt.Sprint(r_fifec(true)), fmt.Sprint(r_fifec(false))) })
	try("r_fige", func() { fmt.Println("r_fige", fmt.Sprint(r_fige(true)), fmt.Sprint(r_fige(false))) })
	try("r_figec", func() { fmt.Println("r_figec", fmt.Sprint(r_figec(true)), fmt.Sprint(r_figec(false))) })
	try("r_fiie", func() { fmt.Println("r_fiie", fmt.Sprint(r_fiie(true)), fmt.Sprint(r_fiie(false))) })
	try("r_fiiec", func() { fmt.Println("r_fiiec", fmt.Sprint(r_fiiec(true)), fmt.Sprint(r_fiiec(false))) })
	try("r_fibe", func() { fmt.Println("r_fibe", fmt.Sprint(r_fibe(true)), fmt.Sprint(r_fibe(false))) })
	try("r_fibec", func() { fmt.Println("r_fibec", fmt.Sprint(r_fibec(true)), fmt.Sprint(r_fibec(false))) })
	try("r_fiee", func() { fmt.Println("r_fiee", fmt.Sprint(r_fiee(true)), fmt.Sprint(r_fiee(false))) })
	try("r_fieec", func() { fmt.Println("r_fieec", fmt.Sprint(r_fieec(true)), fmt.Sprint(r_fieec(false))) })
	try("r_fihe", func() { fmt.Println("r_fihe", fmt.Sprint(r_fihe(true)), fmt.Sprint(r_fihe(false))) })
	try("r_fihec", func() { fmt.Println("r_fihec", fmt.Sprint(r_fihec(true)), fmt.Sprint(r_fihec(false))) })
	try("r_fbse", func() { fmt.Println("r_fbse", fmt.Sprint(r_fbse(true)), fmt.Sprint(r_fbse(false))) })
	try("r_fbsec", func() { fmt.Println("r_fbsec", fmt.Sprint(r_fbsec(true)), fmt.Sprint(r_fbsec(false))) })
	try("r_fbfe", func() { fmt.Println("r_fbfe", fmt.Sprint(r_fbfe(true)), fmt.Sprint(r_fbfe(false))) })
	try("r_fbfec", func() { fmt.Println("r_fbfec", fmt.Sprint(r_fbfec(true)), fmt.Sprint(r_fbfec(false))) })
	try("r_fbge", func() { fmt.Println("r_fbge", fmt.Sprint(r_fbge(true)), fmt.Sprint(r_fbge(false))) })
	try("r_fbgec", func() { fmt.Println("r_fbgec", fmt.Sprint(r_fbgec(true)), fmt.Sprint(r_fbgec(false))) })
	try("r_fbie", func() { fmt.Println("r_fbie", fmt.Sprint(r_fbie(true)), fmt.Sprint(r_fbie(false))) })
	try("r_fbiec", func() { fmt.Println("r_fbiec", fmt.Sprint(r_fbiec(true)), fmt.Sprint(r_fbiec(false))) })
	try("r_fbbe", func() { fmt.Println("r_fbbe", fmt.Sprint(r_fbbe(true)), fmt.Sprint(r_fbbe(false))) })
	try("r_fbbec", func() { fmt.Println("r_fbbec", fmt.Sprint(r_fbbec(true)), fmt.Sprint(r_fbbec(false))) })
	try("r_fbee", func() { fmt.Println("r_fbee", fmt.Sprint(r_fbee(true)), fmt.Sprint(r_fbee(false))) })
	try("r_fbeec", func() { fmt.Println("r_fbeec", fmt.Sprint(r_fbeec(true)), fmt.Sprint(r_fbeec(false))) })
	try("r_fbhe", func() { fmt.Println("r_fbhe", fmt.Sprint(r_fbhe(true)), fmt.Sprint(r_fbhe(false))) })
	try("r_fbhec", func() { fmt.Println("r_fbhec", fmt.Sprint(r_fbhec(true)), fmt.Sprint(r_fbhec(false))) })
	try("r_fese", func() { fmt.Println("r_fese", fmt.Sprint(r_fese(true)), fmt.Sprint(r_fese(false))) })
	try("r_fesec", func() { fmt.Println("r_fesec", fmt.Sprint(r_fesec(true)), fmt.Sprint(r_fesec(false))) })
	try("r_fefe", func() { fmt.Println("r_fefe", fmt.Sprint(r_fefe(true)), fmt.Sprint(r_fefe(false))) })
	try("r_fefec", func() { fmt.Println("r_fefec", fmt.Sprint(r_fefec(true)), fmt.Sprint(r_fefec(false))) })
	try("r_fege", func() { fmt.Println("r_fege", fmt.Sprint(r_fege(true)), fmt.Sprint(r_fege(false))) })
	try("r_fegec", func() { fmt.Println("r_fegec", fmt.Sprint(r_fegec(true)), fmt.Sprint(r_fegec(false))) })
	try("r_feie", func() { fmt.Println("r_feie", fmt.Sprint(r_feie(true)), fmt.Sprint(r_feie(false))) })
	try("r_feiec", func() { fmt.Println("r_feiec", fmt.Sprint(r_feiec(true)), fmt.Sprint(r_feiec(false))) })
	try("r_febe", func() { fmt.Println("r_febe", fmt.Sprint(r_febe(true)), fmt.Sprint(r_febe(false))) })
	try("r_febec", func() { fmt.Println("r_febec", fmt.Sprint(r_febec(true)), fmt.Sprint(r_febec(false))) })
	try("r_feee", func() { fmt.Println("r_feee", fmt.Sprint(r_feee(true)), fmt.Sprint(r_feee(false))) })
	try("r_feeec", func() { fmt.Println("r_feeec", fmt.Sprint(r_feeec(true)), fmt.Sprint(r_feeec(false))) })
	try("r_fehe", func() { fmt.Println("r_fehe", fmt.Sprint(r_fehe(true)), fmt.Sprint(r_fehe(false))) })
	try("r_fehec", func() { fmt.Println("r_fehec", fmt.Sprint(r_fehec(true)), fmt.Sprint(r_fehec(false))) })
	try("r_fhse", func() { fmt.Println("r_fhse", fmt.Sprint(r_fhse(true)), fmt.Sprint(r_fhse(false))) })
	try("r_fhsec", func() { fmt.Println("r_fhsec", fmt.Sprint(r_fhsec(true)), fmt.Sprint(r_fhsec(false))) })
	try("r_fhfe", func() { fmt.Println("r_fhfe", fmt.Sprint(r_fhfe(true)), fmt.Sprint(r_fhfe(false))) })
	try("r_fhfec", func() { fmt.Println("r_fhfec", fmt.Sprint(r_fhfec(true)), fmt.Sprint(r_fhfec(false))) })
	try("r_fhge", func() { fmt.Println("r_fhge", fmt.Sprint(r_fhge(true)), fmt.Sprint(r_fhge(false))) })
	try("r_fhgec", func() { fmt.Println("r_fhgec", fmt.Sprint(r_fhgec(true)), fmt.Sprint(r_fhgec(false))) })
	try("r_fhie", func() { fmt.Println("r_fhie", fmt.Sprint(r_fhie(true)), fmt.Sprint(r_fhie(false))) })
	try("r_fhiec", func() { fmt.Println("r_fhiec", fmt.Sprint(r_fhiec(true)), fmt.Sprint(r_fhiec(false))) })
	try("r_fhbe", func() { fmt.Println("r_fhbe", fmt.Sprint(r_fhbe(true)), fmt.Sprint(r_fhbe(false))) })
	try("r_fhbec", func() { fmt.Println("r_fhbec", fmt.Sprint(r_fhbec(true)), fmt.Sprint(r_fhbec(false))) })
	try("r_fhee", func() { fmt.Println("r_fhee", fmt.Sprint(r_fhee(true)), fmt.Sprint(r_fhee(false))) })
	try("r_fheec", func() { fmt.Println("r_fheec", fmt.Sprint(r_fheec(true)), fmt.Sprint(r_fheec(false))) })
	try("r_fhhe", func() { fmt.Println("r_fhhe", fmt.Sprint(r_fhhe(true)), fmt.Sprint(r_fhhe(false))) })
	try("r_fhhec", func() { fmt.Println("r_fhhec", fmt.Sprint(r_fhhec(true)), fmt.Sprint(r_fhhec(false))) })
	try("r_gsse", func() { fmt.Println("r_gsse", fmt.Sprint(r_gsse(true)), fmt.Sprint(r_gsse(false))) })
	try("r_gssec", func() { fmt.Println("r_gssec", fmt.Sprint(r_gssec(true)), fmt.Sprint(r_gssec(false))) })
	try("r_gsfe", func() { fmt.Println("r_gsfe", fmt.Sprint(r_gsfe(true)), fmt.Sprint(r_gsfe(false))) })
	try("r_gsfec", func() { fmt.Println("r_gsfec", fmt.Sprint(r_gsfec(true)), fmt.Sprint(r_gsfec(false))) })
	try("r_gsge", func() { fmt.Println("r_gsge", fmt.Sprint(r_gsge(true)), fmt.Sprint(r_gsge(false))) })
	try("r_gsgec", func() { fmt.Println("r_gsgec", fmt.Sprint(r_gsgec(true)), fmt.Sprint(r_gsgec(false))) })
	try("r_gsie", func() { fmt.Println("r_gsie", fmt.Sprint(r_gsie(true)), fmt.Sprint(r_gsie(false))) })
	try("r_gsiec", func() { fmt.Println("r_gsiec", fmt.Sprint(r_gsiec(true)), fmt.Sprint(r_gsiec(false))) })
	try("r_gsbe", func() { fmt.Println("r_gsbe", fmt.Sprint(r_gsbe(true)), fmt.Sprint(r_gsbe(false))) })
	try("r_gsbec", func() { fmt.Println("r_gsbec", fmt.Sprint(r_gsbec(true)), fmt.Sprint(r_gsbec(false))) })
	try("r_gsee", func() { fmt.Println("r_gsee", fmt.Sprint(r_gsee(true)), fmt.Sprint(r_gsee(false))) })
	try("r_gseec", func() { fmt.Println("r_gseec", fmt.Sprint(r_gseec(true)), fmt.Sprint(r_gseec(false))) })
	try("r_gshe", func() { fmt.Println("r_gshe", fmt.Sprint(r_gshe(true)), fmt.Sprint(r_gshe(false))) })
	try("r_gshec", func() { fmt.Println("r_gshec", fmt.Sprint(r_gshec(true)), fmt.Sprint(r_gshec(false))) })
	try("r_gfse", func() { fmt.Println("r_gfse", fmt.Sprint(r_gfse(true)), fmt.Sprint(r_gfse(false))) })
	try("r_gfsec", func() { fmt.Println("r_gfsec", fmt.Sprint(r_gfsec(true)), fmt.Sprint(r_gfsec(false))) })
	try("r_gffe", func() { fmt.Println("r_gffe", fmt.Sprint(r_gffe(true)), fmt.Sprint(r_gffe(false))) })
	try("r_gffec", func() { fmt.Println("r_gffec", fmt.Sprint(r_gffec(true)), fmt.Sprint(r_gffec(false))) })
	try("r_gfge", func() { fmt.Println("r_gfge", fmt.Sprint(r_gfge(true)), fmt.Sprint(r_gfge(false))) })
	try("r_gfgec", func() { fmt.Println("r_gfgec", fmt.Sprint(r_gfgec(true)), fmt.Sprint(r_gfgec(false))) })
	try("r_gfie", func() { fmt.Println("r_gfie", fmt.Sprint(r_gfie(true)), fmt.Sprint(r_gfie(false))) })
	try("r_gfiec", func() { fmt.Println("r_gfiec", fmt.Sprint(r_gfiec(true)), fmt.Sprint(r_gfiec(false))) })
	try("r_gfbe", func() { fmt.Println("r_gfbe", fmt.Sprint(r_gfbe(true)), fmt.Sprint(r_gfbe(false))) })
	try("r_gfbec", func() { fmt.Println("r_gfbec", fmt.Sprint(r_gfbec(true)), fmt.Sprint(r_gfbec(false))) })
	try("r_gfee", func() { fmt.Println("r_gfee", fmt.Sprint(r_gfee(true)), fmt.Sprint(r_gfee(false))) })
	try("r_gfeec", func() { fmt.Println("r_gfeec", fmt.Sprint(r_gfeec(true)), fmt.Sprint(r_gfeec(false))) })
	try("r_gfhe", func() { fmt.Println("r_gfhe", fmt.Sprint(r_gfhe(true)), fmt.Sprint(r_gfhe(false))) })
	try("r_gfhec", func() { fmt.Println("r_gfhec", fmt.Sprint(r_gfhec(true)), fmt.Sprint(r_gfhec(false))) })
	try("r_ggse", func() { fmt.Println("r_ggse", fmt.Sprint(r_ggse(true)), fmt.Sprint(r_ggse(false))) })
	try("r_ggsec", func() { fmt.Println("r_ggsec", fmt.Sprint(r_ggsec(true)), fmt.Sprint(r_ggsec(false))) })
	try("r_ggfe", func() { fmt.Println("r_ggfe", fmt.Sprint(r_ggfe(true)), fmt.Sprint(r_ggfe(false))) })
	try("r_ggfec", func() { fmt.Println("r_ggfec", fmt.Sprint(r_ggfec(true)), fmt.Sprint(r_ggfec(false))) })
	try("r_ggge", func() { fmt.Println("r_ggge", fmt.Sprint(r_ggge(true)), fmt.Sprint(r_ggge(false))) })
	try("r_gggec", func() { fmt.Println("r_gggec", fmt.Sprint(r_gggec(true)), fmt.Sprint(r_gggec(false))) })
	try("r_ggie", func() { fmt.Println("r_ggie", fmt.Sprint(r_ggie(true)), fmt.Sprint(r_ggie(false))) })
	try("r_ggiec", func() { fmt.Println("r_ggiec", fmt.Sprint(r_ggiec(true)), fmt.Sprint(r_ggiec(false))) })
	try("r_ggbe", func() { fmt.Println("r_ggbe", fmt.Sprint(r_ggbe(true)), fmt.Sprint(r_ggbe(false))) })
	try("r_ggbec", func() { fmt.Println("r_ggbec", fmt.Sprint(r_ggbec(true)), fmt.Sprint(r_ggbec(false))) })
	try("r_ggee", func() { fmt.Println("r_ggee", fmt.Sprint(r_ggee(true)), fmt.Sprint(r_ggee(false))) })
	try("r_ggeec", func() { fmt.Println("r_ggeec", fmt.Sprint(r_ggeec(true)), fmt.Sprint(r_ggeec(false))) })
	try("r_gghe", func() { fmt.Println("r_gghe", fmt.Sprint(r_gghe(true)), fmt.Sprint(r_gghe(false))) })
	try("r_gghec", func() { fmt.Println("r_gghec", fmt.Sprint(r_gghec(true)), fmt.Sprint(r_gghec(false))) })
	try("r_gise", func() { fmt.Println("r_gise", fmt.Sprint(r_gise(true)), fmt.Sprint(r_gise(false))) })
	try("r_gisec", func() { fmt.Println("r_gisec", fmt.Sprint(r_gisec(true)), fmt.Sprint(r_gisec(false))) })
	try("r_gife", func() { fmt.Println("r_gife", fmt.Sprint(r_gife(true)), fmt.Sprint(r_gife(false))) })
	try("r_gifec", func() { fmt.Println("r_gifec", fmt.Sprint(r_gifec(true)), fmt.Sprint(r_gifec(false))) })
	try("r_gige", func() { fmt.Println("r_gige", fmt.Sprint(r_gige(true)), fmt.Sprint(r_gige(false))) })
	try("r_gigec", func() { fmt.Println("r_gigec", fmt.Sprint(r_gigec(true)), fmt.Sprint(r_gigec(false))) })
	try("r_giie", func() { fmt.Println("r_giie", fmt.Sprint(r_giie(true)), fmt.Sprint(r_giie(false))) })
	try("r_giiec", func() { fmt.Println("r_giiec", fmt.Sprint(r_giiec(true)), fmt.Sprint(r_giiec(false))) })
	try("r_gibe", func() { fmt.Println("r_gibe", fmt.Sprint(r_gibe(true)), fmt.Sprint(r_gibe(false))) })
	try("r_gibec", func() { fmt.Println("r_gibec", fmt.Sprint(r_gibec(true)), fmt.Sprint(r_gibec(false))) })
	try("r_giee", func() { fmt.Println("r_giee", fmt.Sprint(r_giee(true)), fmt.Sprint(r_giee(false))) })
	try("r_gieec", func() { fmt.Println("r_gieec", fmt.Sprint(r_gieec(true)), fmt.Sprint(r_gieec(false))) })
	try("r_gihe", func() { fmt.Println("r_gihe", fmt.Sprint(r_gihe(true)), fmt.Sprint(r_gihe(false))) })
	try("r_gihec", func() { fmt.Println("r_gihec", fmt.Sprint(r_gihec(true)), fmt.Sprint(r_gihec(false))) })
	try("r_gbse", func() { fmt.Println("r_gbse", fmt.Sprint(r_gbse(true)), fmt.Sprint(r_gbse(false))) })
	try("r_gbsec", func() { fmt.Println("r_gbsec", fmt.Sprint(r_gbsec(true)), fmt.Sprint(r_gbsec(false))) })
	try("r_gbfe", func() { fmt.Println("r_gbfe", fmt.Sprint(r_gbfe(true)), fmt.Sprint(r_gbfe(false))) })
	try("r_gbfec", func() { fmt.Println("r_gbfec", fmt.Sprint(r_gbfec(true)), fmt.Sprint(r_gbfec(false))) })
	try("r_gbge", func() { fmt.Println("r_gbge", fmt.Sprint(r_gbge(true)), fmt.Sprint(r_gbge(false))) })
	try("r_gbgec", func() { fmt.Println("r_gbgec", fmt.Sprint(r_gbgec(true)), fmt.Sprint(r_gbgec(false))) })
	try("r_gbie", func() { fmt.Println("r_gbie", fmt.Sprint(r_gbie(true)), fmt.Sprint(r_gbie(false))) })
	try("r_gbiec", func() { fmt.Println("r_gbiec", fmt.Sprint(r_gbiec(true)), fmt.Sprint(r_gbiec(false))) })
	try("r_gbbe", func() { fmt.Println("r_gbbe", fmt.Sprint(r_gbbe(true)), fmt.Sprint(r_gbbe(false))) })
	try("r_gbbec", func() { fmt.Println("r_gbbec", fmt.Sprint(r_gbbec(true)), fmt.Sprint(r_gbbec(false))) })
	try("r_gbee", func() { fmt.Println("r_gbee", fmt.Sprint(r_gbee(true)), fmt.Sprint(r_gbee(false))) })
	try("r_gbeec", func() { fmt.Println("r_gbeec", fmt.Sprint(r_gbeec(true)), fmt.Sprint(r_gbeec(false))) })
	try("r_gbhe", func() { fmt.Println("r_gbhe", fmt.Sprint(r_gbhe(true)), fmt.Sprint(r_gbhe(false))) })
	try("r_gbhec", func() { fmt.Println("r_gbhec", fmt.Sprint(r_gbhec(true)), fmt.Sprint(r_gbhec(false))) })
	try("r_gese", func() { fmt.Println("r_gese", fmt.Sprint(r_gese(true)), fmt.Sprint(r_gese(false))) })
	try("r_gesec", func() { fmt.Println("r_gesec", fmt.Sprint(r_gesec(true)), fmt.Sprint(r_gesec(false))) })
	try("r_gefe", func() { fmt.Println("r_gefe", fmt.Sprint(r_gefe(true)), fmt.Sprint(r_gefe(false))) })
	try("r_gefec", func() { fmt.Println("r_gefec", fmt.Sprint(r_gefec(true)), fmt.Sprint(r_gefec(false))) })
	try("r_gege", func() { fmt.Println("r_gege", fmt.Sprint(r_gege(true)), fmt.Sprint(r_gege(false))) })
	try("r_gegec", func() { fmt.Println("r_gegec", fmt.Sprint(r_gegec(true)), fmt.Sprint(r_gegec(false))) })
	try("r_geie", func() { fmt.Println("r_geie", fmt.Sprint(r_geie(true)), fmt.Sprint(r_geie(false))) })
	try("r_geiec", func() { fmt.Println("r_geiec", fmt.Sprint(r_geiec(true)), fmt.Sprint(r_geiec(false))) })
	try("r_gebe", func() { fmt.Println("r_gebe", fmt.Sprint(r_gebe(true)), fmt.Sprint(r_gebe(false))) })
	try("r_gebec", func() { fmt.Println("r_gebec", fmt.Sprint(r_gebec(true)), fmt.Sprint(r_gebec(false))) })
	try("r_geee", func() { fmt.Println("r_geee", fmt.Sprint(r_geee(true)), fmt.Sprint(r_geee(false))) })
	try("r_geeec", func() { fmt.Println("r_geeec", fmt.Sprint(r_geeec(true)), fmt.Sprint(r_geeec(false))) })
	try("r_gehe", func() { fmt.Println("r_gehe", fmt.Sprint(r_gehe(true)), fmt.Sprint(r_gehe(false))) })
	try("r_gehec", func() { fmt.Println("r_gehec", fmt.Sprint(r_gehec(true)), fmt.Sprint(r_gehec(false))) })
	try("r_ghse", func() { fmt.Println("r_ghse", fmt.Sprint(r_ghse(true)), fmt.Sprint(r_ghse(false))) })
	try("r_ghsec", func() { fmt.Println("r_ghsec", fmt.Sprint(r_ghsec(true)), fmt.Sprint(r_ghsec(false))) })
	try("r_ghfe", func() { fmt.Println("r_ghfe", fmt.Sprint(r_ghfe(true)), fmt.Sprint(r_ghfe(false))) })
	try("r_ghfec", func() { fmt.Println("r_ghfec", fmt.Sprint(r_ghfec(true)), fmt.Sprint(r_ghfec(false))) })
	try("r_ghge", func() { fmt.Println("r_ghge", fmt.Sprint(r_ghge(true)), fmt.Sprint(r_ghge(false))) })
	try("r_ghgec", func() { fmt.Println("r_ghgec", fmt.Sprint(r_ghgec(true)), fmt.Sprint(r_ghgec(false))) })
	try("r_ghie", func() { fmt.Println("r_ghie", fmt.Sprint(r_ghie(true)), fmt.Sprint(r_ghie(false))) })
	try("r_ghiec", func() { fmt.Println("r_ghiec", fmt.Sprint(r_ghiec(true)), fmt.Sprint(r_ghiec(false))) })
	try("r_ghbe", func() { fmt.Println("r_ghbe", fmt.Sprint(r_ghbe(true)), fmt.Sprint(r_ghbe(false))) })
	try("r_ghbec", func() { fmt.Println("r_ghbec", fmt.Sprint(r_ghbec(true)), fmt.Sprint(r_ghbec(false))) })
	try("r_ghee", func() { fmt.Println("r_ghee", fmt.Sprint(r_ghee(true)), fmt.Sprint(r_ghee(false))) })
	try("r_gheec", func() { fmt.Println("r_gheec", fmt.Sprint(r_gheec(true)), fmt.Sprint(r_gheec(false))) })
	try("r_ghhe", func() { fmt.Println("r_ghhe", fmt.Sprint(r_ghhe(true)), fmt.Sprint(r_ghhe(false))) })
	try("r_ghhec", func() { fmt.Println("r_ghhec", fmt.Sprint(r_ghhec(true)), fmt.Sprint(r_ghhec(false))) })
	try("r_isfe", func() { fmt.Println("r_isfe", fmt.Sprint(r_isfe(true)), fmt.Sprint(r_isfe(false))) })
	try("r_isfec", func() { fmt.Println("r_isfec", fmt.Sprint(r_isfec(true)), fmt.Sprint(r_isfec(false))) })
	try("r_isge", func() { fmt.Println("r_isge", fmt.Sprint(r_isge(true)), fmt.Sprint(r_isge(false))) })
	try("r_isgec", func() { fmt.Println("r_isgec", fmt.Sprint(r_isgec(true)), fmt.Sprint(r_isgec(false))) })
	try("r_ifse", func() { fmt.Println("r_ifse", fmt.Sprint(r_ifse(true)), fmt.Sprint(r_ifse(false))) })
	try("r_ifsec", func() { fmt.Println("r_ifsec", fmt.Sprint(r_ifsec(true)), fmt.Sprint(r_ifsec(false))) })
	try("r_iffe", func() { fmt.Println("r_iffe", fmt.Sprint(r_iffe(true)), fmt.Sprint(r_iffe(false))) })
	try("r_iffec", func() { fmt.Println("r_iffec", fmt.Sprint(r_iffec(true)), fmt.Sprint(r_iffec(false))) })
	try("r_ifge", func() { fmt.Println("r_ifge", fmt.Sprint(r_ifge(true)), fmt.Sprint(r_ifge(false))) })
	try("r_ifgec", func() { fmt.Println("r_ifgec", fmt.Sprint(r_ifgec(true)), fmt.Sprint(r_ifgec(false))) })
	try("r_ifie", func() { fmt.Println("r_ifie", fmt.Sprint(r_ifie(true)), fmt.Sprint(r_ifie(false))) })
	try("r_ifiec", func() { fmt.Println("r_ifiec", fmt.Sprint(r_ifiec(true)), fmt.Sprint(r_ifiec(false))) })
	try("r_ifbe", func() { fmt.Println("r_ifbe", fmt.Sprint(r_ifbe(true)), fmt.Sprint(r_ifbe(false))) })
	try("r_ifbec", func() { fmt.Println("r_ifbec", fmt.Sprint(r_ifbec(true)), fmt.Sprint(r_ifbec(false))) })
	try("r_ifee", func() { fmt.Println("r_ifee", fmt.Sprint(r_ifee(true)), fmt.Sprint(r_ifee(false))) })
	try("r_ifeec", func() { fmt.Println("r_ifeec", fmt.Sprint(r_ifeec(true)), fmt.Sprint(r_ifeec(false))) })
	try("r_ifhe", func() { fmt.Println("r_ifhe", fmt.Sprint(r_ifhe(true)), fmt.Sprint(r_ifhe(false))) })
	try("r_ifhec", func() { fmt.Println("r_ifhec", fmt.Sprint(r_ifhec(true)), fmt.Sprint(r_ifhec(false))) })
	try("r_igse", func() { fmt.Println("r_igse", fmt.Sprint(r_igse(true)), fmt.Sprint(r_igse(false))) })
	try("r_igsec", func() { fmt.Println("r_igsec", fmt.Sprint(r_igsec(true)), fmt.Sprint(r_igsec(false))) })
	try("r_igfe", func() { fmt.Println("r_igfe", fmt.Sprint(r_igfe(true)), fmt.Sprint(r_igfe(false))) })
	try("r_igfec", func() { fmt.Println("r_igfec", fmt.Sprint(r_igfec(true)), fmt.Sprint(r_igfec(false))) })
	try("r_igge", func() { fmt.Println("r_igge", fmt.Sprint(r_igge(true)), fmt.Sprint(r_igge(false))) })
	try("r_iggec", func() { fmt.Println("r_iggec", fmt.Sprint(r_iggec(true)), fmt.Sprint(r_iggec(false))) })
	try("r_igie", func() { fmt.Println("r_igie", fmt.Sprint(r_igie(true)), fmt.Sprint(r_igie(false))) })
	try("r_igiec", func() { fmt.Println("r_igiec", fmt.Sprint(r_igiec(true)), fmt.Sprint(r_igiec(false))) })
	try("r_igbe", func() { fmt.Println("r_igbe", fmt.Sprint(r_igbe(true)), fmt.Sprint(r_igbe(false))) })
	try("r_igbec", func() { fmt.Println("r_igbec", fmt.Sprint(r_igbec(true)), fmt.Sprint(r_igbec(false))) })
	try("r_igee", func() { fmt.Println("r_igee", fmt.Sprint(r_igee(true)), fmt.Sprint(r_igee(false))) })
	try("r_igeec", func() { fmt.Println("r_igeec", fmt.Sprint(r_igeec(true)), fmt.Sprint(r_igeec(false))) })
	try("r_ighe", func() { fmt.Println("r_ighe", fmt.Sprint(r_ighe(true)), fmt.Sprint(r_ighe(false))) })
	try("r_ighec", func() { fmt.Println("r_ighec", fmt.Sprint(r_ighec(true)), fmt.Sprint(r_ighec(false))) })
	try("r_iife", func() { fmt.Println("r_iife", fmt.Sprint(r_iife(true)), fmt.Sprint(r_iife(false))) })
	try("r_iifec", func() { fmt.Println("r_iifec", fmt.Sprint(r_iifec(true)), fmt.Sprint(r_iifec(false))) })
	try("r_iige", func() { fmt.Println("r_iige", fmt.Sprint(r_iige(true)), fmt.Sprint(r_iige(false))) })
	try("r_iigec", func() { fmt.Println("r_iigec", fmt.Sprint(r_iigec(true)), fmt.Sprint(r_iigec(false))) })
	try("r_ibfe", func() { fmt.Println("r_ibfe", fmt.Sprint(r_ibfe(true)), fmt.Sprint(r_ibfe(false))) })
	try("r_ibfec", func() { fmt.Println("r_ibfec", fmt.Sprint(r_ibfec(true)), fmt.Sprint(r_ibfec(false))) })
	try("r_ibge", func() { fmt.Println("r_ibge", fmt.Sprint(r_ibge(true)), fmt.Sprint(r_ibge(false))) })
	try("r_ibgec", func() { fmt.Println("r_ibgec", fmt.Sprint(r_ibgec(true)), fmt.Sprint(r_ibgec(false))) })
	try("r_iefe", func() { fmt.Println("r_iefe", fmt.Sprint(r_iefe(true)), fmt.Sprint(r_iefe(false))) })
	try("r_iefec", func() { fmt.Println("r_iefec", fmt.Sprint(r_iefec(true)), fmt.Sprint(r_iefec(false))) })
	try("r_iege", func() { fmt.Println("r_iege", fmt.Sprint(r_iege(true)), fmt.Sprint(r_iege(false))) })
	try("r_iegec", func() { fmt.Println("r_iegec", fmt.Sprint(r_iegec(true)), fmt.Sprint(r_iegec(false))) })
	try("r_ihfe", func() { fmt.Println("r_ihfe", fmt.Sprint(r_ihfe(true)), fmt.Sprint(r_ihfe(false))) })
	try("r_ihfec", func() { fmt.Println("r_ihfec", fmt.Sprint(r_ihfec(true)), fmt.Sprint(r_ihfec(false))) })
	try("r_ihge", func() { fmt.Println("r_ihge", fmt.Sprint(r_ihge(true)), fmt.Sprint(r_ihge(false))) })
	try("r_ihgec", func() { fmt.Println("r_ihgec", fmt.Sprint(r_ihgec(true)), fmt.Sprint(r_ihgec(false))) })
	try("r_bsfe", func() { fmt.Println("r_bsfe", fmt.Sprint(r_bsfe(true)), fmt.Sprint(r_bsfe(false))) })
	try("r_bsfec", func() { fmt.Println("r_bsfec", fmt.Sprint(r_bsfec(true)), fmt.Sprint(r_bsfec(false))) })
	try("r_bsge", func() { fmt.Println("r_bsge", fmt.Sprint(r_bsge(true)), fmt.Sprint(r_bsge(false))) })
	try("r_bsgec", func() { fmt.Println("r_bsgec", fmt.Sprint(r_bsgec(true)), fmt.Sprint(r_bsgec(false))) })
	try("r_bfse", func() { fmt.Println("r_bfse", fmt.Sprint(r_bfse(true)), fmt.Sprint(r_bfse(false))) })
	try("r_bfsec", func() { fmt.Println("r_bfsec", fmt.Sprint(r_bfsec(true)), fmt.Sprint(r_bfsec(false))) })
	try("r_bffe", func() { fmt.Println("r_bffe", fmt.Sprint(r_bffe(true)), fmt.Sprint(r_bffe(false))) })
	try("r_bffec", func() { fmt.Println("r_bffec", fmt.Sprint(r_bffec(true)), fmt.Sprint(r_bffec(false))) })
	try("r_bfge", func() { fmt.Println("r_bfge", fmt.Sprint(r_bfge(true)), fmt.Sprint(r_bfge(false))) })
	try("r_bfgec", func() { fmt.Println("r_bfgec", fmt.Sprint(r_bfgec(true)), fmt.Sprint(r_bfgec(false))) })
	try("r_bfie", func() { fmt.Println("r_bfie", fmt.Sprint(r_bfie(true)), fmt.Sprint(r_bfie(false))) })
	try("r_bfiec", func() { fmt.Println("r_bfiec", fmt.Sprint(r_bfiec(true)), fmt.Sprint(r_bfiec(false))) })
	try("r_bfbe", func() { fmt.Println("r_bfbe", fmt.Sprint(r_bfbe(true)), fmt.Sprint(r_bfbe(false))) })
	try("r_bfbec", func() { fmt.Println("r_bfbec", fmt.Sprint(r_bfbec(true)), fmt.Sprint(r_bfbec(false))) })
	try("r_bfee", func() { fmt.Println("r_bfee", fmt.Sprint(r_bfee(true)), fmt.Sprint(r_bfee(false))) })
	try("r_bfeec", func() { fmt.Println("r_bfeec", fmt.Sprint(r_bfeec(true)), fmt.Sprint(r_bfeec(false))) })
	try("r_bfhe", func() { fmt.Println("r_bfhe", fmt.Sprint(r_bfhe(true)), fmt.Sprint(r_bfhe(false))) })
	try("r_bfhec", func() { fmt.Println("r_bfhec", fmt.Sprint(r_bfhec(true)), fmt.Sprint(r_bfhec(false))) })
	try("r_bgse", func() { fmt.Println("r_bgse", fmt.Sprint(r_bgse(true)), fmt.Sprint(r_bgse(false))) })
	try("r_bgsec", func() { fmt.Println("r_bgsec", fmt.Sprint(r_bgsec(true)), fmt.Sprint(r_bgsec(false))) })
	try("r_bgfe", func() { fmt.Println("r_bgfe", fmt.Sprint(r_bgfe(true)), fmt.Sprint(r_bgfe(false))) })
	try("r_bgfec", func() { fmt.Println("r_bgfec", fmt.Sprint(r_bgfec(true)), fmt.Sprint(r_bgfec(false))) })
	try("r_bgge", func() { fmt.Println("r_bgge", fmt.Sprint(r_bgge(true)), fmt.Sprint(r_bgge(false))) })
	try("r_bggec", func() { fmt.Println("r_bggec", fmt.Sprint(r_bggec(true)), fmt.Sprint(r_bggec(false))) })
	try("r_bgie", func() { fmt.Println("r_bgie", fmt.Sprint(r_bgie(true)), fmt.Sprint(r_bgie(false))) })
	try("r_bgiec", func() { fmt.Println("r_bgiec", fmt.Sprint(r_bgiec(true)), fmt.Sprint(r_bgiec(false))) })
	try("r_bgbe", func() { fmt.Println("r_bgbe", fmt.Sprint(r_bgbe(true)), fmt.Sprint(r_bgbe(false))) })
	try("r_bgbec", func() { fmt.Println("r_bgbec", fmt.Sprint(r_bgbec(true)), fmt.Sprint(r_bgbec(false))) })
	try("r_bgee", func() { fmt.Println("r_bgee", fmt.Sprint(r_bgee(true)), fmt.Sprint(r_bgee(false))) })
	try("r_bgeec", func() { fmt.Println("r_bgeec", fmt.Sprint(r_bgeec(true)), fmt.Sprint(r_bgeec(false))) })
	try("r_bghe", func() { fmt.Println("r_bghe", fmt.Sprint(r_bghe(true)), fmt.Sprint(r_bghe(false))) })
	try("r_bghec", func() { fmt.Println("r_bghec", fmt.Sprint(r_bghec(true)), fmt.Sprint(r_bghec(false))) })
	try("r_bife", func() { fmt.Println("r_bife", fmt.Sprint(r_bife(true)), fmt.Sprint(r_bife(false))) })
	try("r_bifec", func() { fmt.Println("r_bifec", fmt.Sprint(r_bifec(true)), fmt.Sprint(r_bifec(false))) })
	try("r_bige", func() { fmt.Println("r_bige", fmt.Sprint(r_bige(true)), fmt.Sprint(r_bige(false))) })
	try("r_bigec", func() { fmt.Println("r_bigec", fmt.Sprint(r_bigec(true)), fmt.Sprint(r_bigec(false))) })
	try("r_bbfe", func() { fmt.Println("r_bbfe", fmt.Sprint(r_bbfe(true)), fmt.Sprint(r_bbfe(false))) })
	try("r_bbfec", func() { fmt.Println("r_bbfec", fmt.Sprint(r_bbfec(true)), fmt.Sprint(r_bbfec(false))) })
	try("r_bbge", func() { fmt.Println("r_bbge", fmt.Sprint(r_bbge(true)), fmt.Sprint(r_bbge(false))) })
	try("r_bbgec", func() { fmt.Println("r_bbgec", fmt.Sprint(r_bbgec(true)), fmt.Sprint(r_bbgec(false))) })
	try("r_befe", func() { fmt.Println("r_befe", fmt.Sprint(r_befe(true)), fmt.Sprint(r_befe(false))) })
	try("r_befec", func() { fmt.Println("r_befec", fmt.Sprint(r_befec(true)), fmt.Sprint(r_befec(false))) })
	try("r_bege", func() { fmt.Println("r_bege", fmt.Sprint(r_bege(true)), fmt.Sprint(r_bege(false))) })
	try("r_begec", func() { fmt.Println("r_begec", fmt.Sprint(r_begec(true)), fmt.Sprint(r_begec(false))) })
	try("r_bhfe", func() { fmt.Println("r_bhfe", fmt.Sprint(r_bhfe(true)), fmt.Sprint(r_bhfe(false))) })
	try("r_bhfec", func() { fmt.Println("r_bhfec", fmt.Sprint(r_bhfec(true)), fmt.Sprint(r_bhfec(false))) })
	try("r_bhge", func() { fmt.Println("r_bhge", fmt.Sprint(r_bhge(true)), fmt.Sprint(r_bhge(false))) })
	try("r_bhgec", func() { fmt.Println("r_bhgec", fmt.Sprint(r_bhgec(true)), fmt.Sprint(r_bhgec(false))) })
	try("r_esfe", func() { fmt.Println("r_esfe", fmt.Sprint(r_esfe(true)), fmt.Sprint(r_esfe(false))) })
	try("r_esfec", func() { fmt.Println("r_esfec", fmt.Sprint(r_esfec(true)), fmt.Sprint(r_esfec(false))) })
	try("r_esge", func() { fmt.Println("r_esge", fmt.Sprint(r_esge(true)), fmt.Sprint(r_esge(false))) })
	try("r_esgec", func() { fmt.Println("r_esgec", fmt.Sprint(r_esgec(true)), fmt.Sprint(r_esgec(false))) })
	try("r_efse", func() { fmt.Println("r_efse", fmt.Sprint(r_efse(true)), fmt.Sprint(r_efse(false))) })
	try("r_efsec", func() { fmt.Println("r_efsec", fmt.Sprint(r_efsec(true)), fmt.Sprint(r_efsec(false))) })
	try("r_effe", func() { fmt.Println("r_effe", fmt.Sprint(r_effe(true)), fmt.Sprint(r_effe(false))) })
	try("r_effec", func() { fmt.Println("r_effec", fmt.Sprint(r_effec(true)), fmt.Sprint(r_effec(false))) })
	try("r_efge", func() { fmt.Println("r_efge", fmt.Sprint(r_efge(true)), fmt.Sprint(r_efge(false))) })
	try("r_efgec", func() { fmt.Println("r_efgec", fmt.Sprint(r_efgec(true)), fmt.Sprint(r_efgec(false))) })
	try("r_efie", func() { fmt.Println("r_efie", fmt.Sprint(r_efie(true)), fmt.Sprint(r_efie(false))) })
	try("r_efiec", func() { fmt.Println("r_efiec", fmt.Sprint(r_efiec(true)), fmt.Sprint(r_efiec(false))) })
	try("r_efbe", func() { fmt.Println("r_efbe", fmt.Sprint(r_efbe(true)), fmt.Sprint(r_efbe(false))) })
	try("r_efbec", func() { fmt.Println("r_efbec", fmt.Sprint(r_efbec(true)), fmt.Sprint(r_efbec(false))) })
	try("r_efee", func() { fmt.Println("r_efee", fmt.Sprint(r_efee(true)), fmt.Sprint(r_efee(false))) })
	try("r_efeec", func() { fmt.Println("r_efeec", fmt.Sprint(r_efeec(true)), fmt.Sprint(r_efeec(false))) })
	try("r_efhe", func() { fmt.Println("r_efhe", fmt.Sprint(r_efhe(true)), fmt.Sprint(r_efhe(false))) })
	try("r_efhec", func() { fmt.Println("r_efhec", fmt.Sprint(r_efhec(true)), fmt.Sprint(r_efhec(false))) })
	try("r_egse", func() { fmt.Println("r_egse", fmt.Sprint(r_egse(true)), fmt.Sprint(r_egse(false))) })
	try("r_egsec", func() { fmt.Println("r_egsec", fmt.Sprint(r_egsec(true)), fmt.Sprint(r_egsec(false))) })
	try("r_egfe", func() { fmt.Println("r_egfe", fmt.Sprint(r_egfe(true)), fmt.Sprint(r_egfe(false))) })
	try("r_egfec", func() { fmt.Println("r_egfec", fmt.Sprint(r_egfec(true)), fmt.Sprint(r_egfec(false))) })
	try("r_egge", func() { fmt.Println("r_egge", fmt.Sprint(r_egge(true)), fmt.Sprint(r_egge(false))) })
	try("r_eggec", func() { fmt.Println("r_eggec", fmt.Sprint(r_eggec(true)), fmt.Sprint(r_eggec(false))) })
	try("r_egie", func() { fmt.Println("r_egie", fmt.Sprint(r_egie(true)), fmt.Sprint(r_egie(false))) })
	try("r_egiec", func() { fmt.Println("r_egiec", fmt.Sprint(r_egiec(true)), fmt.Sprint(r_egiec(false))) })
	try("r_egbe", func() { fmt.Println("r_egbe", fmt.Sprint(r_egbe(true)), fmt.Sprint(r_egbe(false))) })
	try("r_egbec", func() { fmt.Println("r_egbec", fmt.Sprint(r_egbec(true)), fmt.Sprint(r_egbec(false))) })
	try("r_egee", func() { fmt.Println("r_egee", fmt.Sprint(r_egee(true)), fmt.Sprint(r_egee(false))) })
	try("r_egeec", func() { fmt.Println("r_egeec", fmt.Sprint(r_egeec(true)), fmt.Sprint(r_egeec(false))) })
	try("r_eghe", func() { fmt.Println("r_eghe", fmt.Sprint(r_eghe(true)), fmt.Sprint(r_eghe(false))) })
	try("r_eghec", func() { fmt.Println("r_eghec", fmt.Sprint(r_eghec(true)), fmt.Sprint(r_eghec(false))) })
	try("r_eife", func() { fmt.Println("r_eife", fmt.Sprint(r_eife(true)), fmt.Sprint(r_eife(false))) })
	try("r_eifec", func() { fmt.Println("r_eifec", fmt.Sprint(r_eifec(true)), fmt.Sprint(r_eifec(false))) })
	try("r_eige", func() { fmt.Println("r_eige", fmt.Sprint(r_eige(true)), fmt.Sprint(r_eige(false))) })
	try("r_eigec", func() { fmt.Println("r_eigec", fmt.Sprint(r_eigec(true)), fmt.Sprint(r_eigec(false))) })
	try("r_ebfe", func() { fmt.Println("r_ebfe", fmt.Sprint(r_ebfe(true)), fmt.Sprint(r_ebfe(false))) })
	try("r_ebfec", func() { fmt.Println("r_ebfec", fmt.Sprint(r_ebfec(true)), fmt.Sprint(r_ebfec(false))) })
	try("r_ebge", func() { fmt.Println("r_ebge", fmt.Sprint(r_ebge(true)), fmt.Sprint(r_ebge(false))) })
	try("r_ebgec", func() { fmt.Println("r_ebgec", fmt.Sprint(r_ebgec(true)), fmt.Sprint(r_ebgec(false))) })
	try("r_eefe", func() { fmt.Println("r_eefe", fmt.Sprint(r_eefe(true)), fmt.Sprint(r_eefe(false))) })
	try("r_eefec", func() { fmt.Println("r_eefec", fmt.Sprint(r_eefec(true)), fmt.Sprint(r_eefec(false))) })
	try("r_eege", func() { fmt.Println("r_eege", fmt.Sprint(r_eege(true)), fmt.Sprint(r_eege(false))) })
	try("r_eegec", func() { fmt.Println("r_eegec", fmt.Sprint(r_eegec(true)), fmt.Sprint(r_eegec(false))) })
	try("r_ehfe", func() { fmt.Println("r_ehfe", fmt.Sprint(r_ehfe(true)), fmt.Sprint(r_ehfe(false))) })
	try("r_ehfec", func() { fmt.Println("r_ehfec", fmt.Sprint(r_ehfec(true)), fmt.Sprint(r_ehfec(false))) })
	try("r_ehge", func() { fmt.Println("r_ehge", fmt.Sprint(r_ehge(true)), fmt.Sprint(r_ehge(false))) })
	try("r_ehgec", func() { fmt.Println("r_ehgec", fmt.Sprint(r_ehgec(true)), fmt.Sprint(r_ehgec(false))) })
	try("r_hsfe", func() { fmt.Println("r_hsfe", fmt.Sprint(r_hsfe(true)), fmt.Sprint(r_hsfe(false))) })
	try("r_hsfec", func() { fmt.Println("r_hsfec", fmt.Sprint(r_hsfec(true)), fmt.Sprint(r_hsfec(false))) })
	try("r_hsge", func() { fmt.Println("r_hsge", fmt.Sprint(r_hsge(true)), fmt.Sprint(r_hsge(false))) })
	try("r_hsgec", func() { fmt.Println("r_hsgec", fmt.Sprint(r_hsgec(true)), fmt.Sprint(r_hsgec(false))) })
	try("r_hfse", func() { fmt.Println("r_hfse", fmt.Sprint(r_hfse(true)), fmt.Sprint(r_hfse(false))) })
	try("r_hfsec", func() { fmt.Println("r_hfsec", fmt.Sprint(r_hfsec(true)), fmt.Sprint(r_hfsec(false))) })
	try("r_hffe", func() { fmt.Println("r_hffe", fmt.Sprint(r_hffe(true)), fmt.Sprint(r_hffe(false))) })
	try("r_hffec", func() { fmt.Println("r_hffec", fmt.Sprint(r_hffec(true)), fmt.Sprint(r_hffec(false))) })
	try("r_hfge", func() { fmt.Println("r_hfge", fmt.Sprint(r_hfge(true)), fmt.Sprint(r_hfge(false))) })
	try("r_hfgec", func() { fmt.Println("r_hfgec", fmt.Sprint(r_hfgec(true)), fmt.Sprint(r_hfgec(false))) })
	try("r_hfie", func() { fmt.Println("r_hfie", fmt.Sprint(r_hfie(true)), fmt.Sprint(r_hfie(false))) })
	try("r_hfiec", func() { fmt.Println("r_hfiec", fmt.Sprint(r_hfiec(true)), fmt.Sprint(r_hfiec(false))) })
	try("r_hfbe", func() { fmt.Println("r_hfbe", fmt.Sprint(r_hfbe(true)), fmt.Sprint(r_hfbe(false))) })
	try("r_hfbec", func() { fmt.Println("r_hfbec", fmt.Sprint(r_hfbec(true)), fmt.Sprint(r_hfbec(false))) })
	try("r_hfee", func() { fmt.Println("r_hfee", fmt.Sprint(r_hfee(true)), fmt.Sprint(r_hfee(false))) })
	try("r_hfeec", func() { fmt.Println("r_hfeec", fmt.Sprint(r_hfeec(true)), fmt.Sprint(r_hfeec(false))) })
	try("r_hfhe", func() { fmt.Println("r_hfhe", fmt.Sprint(r_hfhe(true)), fmt.Sprint(r_hfhe(false))) })
	try("r_hfhec", func() { fmt.Println("r_hfhec", fmt.Sprint(r_hfhec(true)), fmt.Sprint(r_hfhec(false))) })
	try("r_hgse", func() { fmt.Println("r_hgse", fmt.Sprint(r_hgse(true)), fmt.Sprint(r_hgse(false))) })
	try("r_hgsec", func() { fmt.Println("r_hgsec", fmt.Sprint(r_hgsec(true)), fmt.Sprint(r_hgsec(false))) })
	try("r_hgfe", func() { fmt.Println("r_hgfe", fmt.Sprint(r_hgfe(true)), fmt.Sprint(r_hgfe(false))) })
	try("r_hgfec", func() { fmt.Println("r_hgfec", fmt.Sprint(r_hgfec(true)), fmt.Sprint(r_hgfec(false))) })
	try("r_hgge", func() { fmt.Println("r_hgge", fmt.Sprint(r_hgge(true)), fmt.Sprint(r_hgge(false))) })
	try("r_hggec", func() { fmt.Println("r_hggec", fmt.Sprint(r_hggec(true)), fmt.Sprint(r_hggec(false))) })
	try("r_hgie", func() { fmt.Println("r_hgie", fmt.Sprint(r_hgie(true)), fmt.Sprint(r_hgie(false))) })
	try("r_hgiec", func() { fmt.Println("r_hgiec", fmt.Sprint(r_hgiec(true)), fmt.Sprint(r_hgiec(false))) })
	try("r_hgbe", func() { fmt.Println("r_hgbe", fmt.Sprint(r_hgbe(true)), fmt.Sprint(r_hgbe(false))) })
	try("r_hgbec", func() { fmt.Println("r_hgbec", fmt.Sprint(r_hgbec(true)), fmt.Sprint(r_hgbec(false))) })
	try("r_hgee", func() { fmt.Println("r_hgee", fmt.Sprint(r_hgee(true)), fmt.Sprint(r_hgee(false))) })
	try("r_hgeec", func() { fmt.Println("r_hgeec", fmt.Sprint(r_hgeec(true)), fmt.Sprint(r_hgeec(false))) })
	try("r_hghe", func() { fmt.Println("r_hghe", fmt.Sprint(r_hghe(true)), fmt.Sprint(r_hghe(false))) })
	try("r_hghec", func() { fmt.Println("r_hghec", fmt.Sprint(r_hghec(true)), fmt.Sprint(r_hghec(false))) })
	try("r_hife", func() { fmt.Println("r_hife", fmt.Sprint(r_hife(true)), fmt.Sprint(r_hife(false))) })
	try("r_hifec", func() { fmt.Println("r_hifec", fmt.Sprint(r_hifec(true)), fmt.Sprint(r_hifec(false))) })
	try("r_hige", func() { fmt.Println("r_hige", fmt.Sprint(r_hige(true)), fmt.Sprint(r_hige(false))) })
	try("r_higec", func() { fmt.Println("r_higec", fmt.Sprint(r_higec(true)), fmt.Sprint(r_higec(false))) })
	try("r_hbfe", func() { fmt.Println("r_hbfe", fmt.Sprint(r_hbfe(true)), fmt.Sprint(r_hbfe(false))) })
	try("r_hbfec", func() { fmt.Println("r_hbfec", fmt.Sprint(r_hbfec(true)), fmt.Sprint(r_hbfec(false))) })
	try("r_hbge", func() { fmt.Println("r_hbge", fmt.Sprint(r_hbge(true)), fmt.Sprint(r_hbge(false))) })
	try("r_hbgec", func() { fmt.Println("r_hbgec", fmt.Sprint(r_hbgec(true)), fmt.Sprint(r_hbgec(false))) })
	try("r_hefe", func() { fmt.Println("r_hefe", fmt.Sprint(r_hefe(true)), fmt.Sprint(r_hefe(false))) })
	try("r_hefec", func() { fmt.Println("r_hefec", fmt.Sprint(r_hefec(true)), fmt.Sprint(r_hefec(false))) })
	try("r_hege", func() { fmt.Println("r_hege", fmt.Sprint(r_hege(true)), fmt.Sprint(r_hege(false))) })
	try("r_hegec", func() { fmt.Println("r_hegec", fmt.Sprint(r_hegec(true)), fmt.Sprint(r_hegec(false))) })
	try("r_hhfe", func() { fmt.Println("r_hhfe", fmt.Sprint(r_hhfe(true)), fmt.Sprint(r_hhfe(false))) })
	try("r_hhfec", func() { fmt.Println("r_hhfec", fmt.Sprint(r_hhfec(true)), fmt.Sprint(r_hhfec(false))) })
	try("r_hhge", func() { fmt.Println("r_hhge", fmt.Sprint(r_hhge(true)), fmt.Sprint(r_hhge(false))) })
	try("r_hhgec", func() { fmt.Println("r_hhgec", fmt.Sprint(r_hhgec(true)), fmt.Sprint(r_hhgec(false))) })
}

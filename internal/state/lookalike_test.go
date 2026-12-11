package state

import "testing"

func TestRiskyKeyLookalikes(t *testing.T) {
	for key, want := range map[string]bool{
		"pаssword":    true, // Cyrillic а
		"DB_PASSWΟRD": true, // Greek Ο
		"ｔｏｋｅｎ":       true, // fullwidth
		"𝐬𝐞𝐜𝐫𝐞𝐭":      true, // mathematical bold
		"𝟙_api_key":   true,
		"passаword":   true, // dropping the letter still matches
		"Größe":       false,
		"région":      false,
		"bucket":      false,
	} {
		if got := RiskyKey(key); got != want {
			t.Errorf("RiskyKey(%q) = %v", key, got)
		}
	}
}

func TestRiskyKeyShortSecretNames(t *testing.T) {
	for key, want := range map[string]bool{
		"pass": true, "db_pass": true, "admin-pass": true, "dsn": true, "pwd": true, "psk": true, "pre_shared_key": true,
		"shared_key": true, "kms_master_key_id": false,
		"bypass": false, "compass": false, "passive": false, "password_policy_name": true, "region": false,
	} {
		if got := RiskyKey(key); got != want {
			t.Errorf("RiskyKey(%q) = %v", key, got)
		}
	}
}

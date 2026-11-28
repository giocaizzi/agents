package provider

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
)

type ompData struct {
	Access           string  `json:"access"`
	Refresh          string  `json:"refresh"`
	Expires          float64 `json:"expires"`
	AccountID        string  `json:"accountId"`
	Email            string  `json:"email"`
	Key              string  `json:"key"`
	EnterpriseURL    string  `json:"enterpriseUrl"`
	EnterpriseDomain string  `json:"enterpriseDomain"`
}

// readOmp reads oh-my-pi's SQLite auth_credentials table from ~/.omp/agent/agent.db.
func readOmp(st Store) []Account {
	db := filepath.Join(st.Home(), ".omp", "agent", "agent.db")
	rows, err := st.OmpCredentials(db)
	if err != nil {
		if isNotExist(err) {
			return nil
		}
		return []Account{unreadable("omp", harnessOMP)}
	}
	return ompRowAccounts(st, rows)
}

func ompRowAccounts(st Store, rows []OmpRow) []Account {
	var out []Account
	for _, r := range rows {
		if strings.HasPrefix(r.Provider, "mcp_oauth:") {
			continue
		}
		var d ompData
		if err := json.Unmarshal(r.Data, &d); err != nil {
			a := unreadable(r.Provider, harnessOMP)
			a.Source = srcSQLite
			out = append(out, a)
			continue
		}
		prov := r.Provider
		if r.Provider == piCodexKey {
			prov = OpenAI
		}
		typ := normalizeTenantType(r.CredentialType)
		out = append(out, tenantEntry{
			harness:      harnessOMP,
			provider:     prov,
			storeKey:     r.Provider,
			rowID:        strconv.FormatInt(r.ID, 10),
			typ:          typ,
			access:       d.Access,
			refresh:      d.Refresh,
			key:          d.Key,
			expires:      msTime(d.Expires),
			accountID:    d.AccountID,
			label:        d.Email,
			host:         cmp.Or(d.EnterpriseURL, d.EnterpriseDomain),
			inactive:     r.DisabledCause != "",
			source:       srcSQLite,
			tokenSharing: r.Provider == piOpenAIKey && typ == tenantOAuth,
		}.account(st.Now()))
	}
	return out
}

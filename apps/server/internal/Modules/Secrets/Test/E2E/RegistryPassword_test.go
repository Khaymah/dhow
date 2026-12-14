package e2e_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestARegistryPasswordShorterThanFourBytesIsRefused(t *testing.T) {
	w := newWorld(t)
	path := w.projectPath("/registry-credentials")
	for _, short := range []string{"a", "abc"} {
		res := post(w.owner, path, map[string]string{"Host": "short.example.com", "Username": "robot", "Password": short})
		requireError(t, res, http.StatusUnprocessableEntity, "REGISTRY_CREDENTIAL_TOO_SHORT")
		assertNoValue(t, res.Raw, `"`+short+`"`)
	}
	ok := post(w.owner, path, map[string]string{"Host": "short.example.com", "Username": "robot", "Password": "abcd"})
	require.Equal(t, http.StatusCreated, ok.Status, string(ok.Raw))
	var r registryView
	ok.Decode(t, &r)
	requireError(t, put(w.owner, path+"/"+r.Id, map[string]string{"Username": "robot", "Password": "abc"}),
		http.StatusUnprocessableEntity, "REGISTRY_CREDENTIAL_TOO_SHORT")
}

func TestTheShortRegistryPasswordRefusalIsTranslatedByTheServer(t *testing.T) {
	w := newWorld(t)
	body := map[string]string{"Host": "short.example.com", "Username": "robot", "Password": "abc"}
	for lang, want := range map[string]string{"ar": "كلمة سر السجل قصيرة", "en": "registry password is too short"} {
		res := w.owner.Do(apptestRequest(http.MethodPost, w.projectPath("/registry-credentials"), body, map[string]string{"Accept-Language": lang}))
		require.NotNil(t, res.Error, string(res.Raw))
		assert.Contains(t, res.Error.Message, want, lang)
		assert.Equal(t, "REGISTRY_CREDENTIAL_TOO_SHORT", res.Error.Code)
	}
}

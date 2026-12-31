package app

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTheme(t *testing.T) {
	a, store := newDuplicatesApp(t)

	choice, err := a.GetTheme()
	require.NoError(t, err)
	require.Empty(t, choice)
	red, _, _ := WindowBackground(store)
	require.Equal(t, uint8(22), red)

	require.NoError(t, a.SaveTheme("system", "light"))
	choice, err = a.GetTheme()
	require.NoError(t, err)
	require.Equal(t, "system", choice)
	red, green, blue := WindowBackground(store)
	require.Equal(t, [3]uint8{242, 242, 242}, [3]uint8{red, green, blue})

	require.Error(t, a.SaveTheme("sepia", "light"))
	require.Error(t, a.SaveTheme("light", "system"))
	choice, err = a.GetTheme()
	require.NoError(t, err)
	require.Equal(t, "system", choice, "a refused save changes nothing")
}

func TestResetAppConfigKeepsTheTheme(t *testing.T) {
	a, store := newDuplicatesApp(t)
	require.NoError(t, a.SaveTheme("system", "light"))

	_, err := a.ResetAppConfig()
	require.NoError(t, err)

	choice, err := a.GetTheme()
	require.NoError(t, err)
	require.Equal(t, "system", choice)
	red, _, _ := WindowBackground(store)
	require.Equal(t, uint8(242), red)
}

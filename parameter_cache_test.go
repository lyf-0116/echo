// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: © 2015 LabStack LLC and Echo contributors

package echo

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestContextQueryParamCacheFollowsRequestReplacement(t *testing.T) {
	e := New()
	first := httptest.NewRequest(http.MethodGet, "/old?tenant=old&keep=1", nil)
	c := e.NewContext(first, nil)

	assert.Equal(t, "old", c.QueryParam("tenant"))
	assert.Equal(t, "old", c.QueryParams().Get("tenant"))
	assert.Equal(t, "old", c.QueryParam("tenant"))

	second := httptest.NewRequest(http.MethodGet, "/new?tenant=new&keep=2", nil)
	c.SetRequest(second)

	assert.Same(t, second, c.Request())
	assert.Nil(t, c.query)
	assert.Equal(t, "new", c.QueryParam("tenant"))
	assert.Equal(t, "2", c.QueryParam("keep"))
	assert.Equal(t, []string{"new"}, c.QueryParams()["tenant"])
	assert.Equal(t, []string{"2"}, c.QueryParams()["keep"])
	assert.Equal(t, "new", c.QueryParam("tenant"))
}

func TestContextQueryParamCacheOrderDoesNotChangeRewriteResult(t *testing.T) {
	for _, primeWithFullTable := range []bool{false, true} {
		t.Run(map[bool]string{false: "single key first", true: "full table first"}[primeWithFullTable], func(t *testing.T) {
			e := New()
			c := e.NewContext(httptest.NewRequest(http.MethodGet, "/old?tenant=old", nil), nil)
			if primeWithFullTable {
				_ = c.QueryParams()
			} else {
				_ = c.QueryParam("tenant")
			}

			c.SetRequest(httptest.NewRequest(http.MethodGet, "/new?tenant=new", nil))

			assert.Equal(t, "new", c.QueryParam("tenant"))
			assert.Equal(t, "new", c.QueryParams().Get("tenant"))
		})
	}
}

func TestContextQueryParamCacheFollowsRewrittenRawQuery(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/route?tenant=old&keep=1", nil)
	c := New().NewContext(req, nil)

	_ = c.QueryParams()
	req.URL.RawQuery = "tenant=new&keep=2"

	assert.Equal(t, "new", c.QueryParam("tenant"))
	assert.Equal(t, "2", c.QueryParam("keep"))
	assert.Equal(t, []string{"new"}, c.QueryParams()["tenant"])
	assert.Equal(t, []string{"2"}, c.QueryParams()["keep"])
	assert.Equal(t, "new", c.QueryParam("tenant"))
}

func TestContextQueryCacheResetOnContextReset(t *testing.T) {
	e := New()
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/old?tenant=old", nil), nil)
	_ = c.QueryParams()

	recorder := httptest.NewRecorder()
	c.Reset(httptest.NewRequest(http.MethodGet, "/new?tenant=new", nil), recorder)

	assert.Equal(t, "new", c.QueryParam("tenant"))
	assert.Equal(t, "new", c.QueryParams().Get("tenant"))
}

func TestContextQueryCacheCoherentThroughRewriteMiddleware(t *testing.T) {
	for _, primeWithFullTable := range []bool{false, true} {
		t.Run(map[bool]string{false: "single key read before rewrite", true: "full table read before rewrite"}[primeWithFullTable], func(t *testing.T) {
			e := New()
			e.Use(func(next HandlerFunc) HandlerFunc {
				return func(c *Context) error {
					if primeWithFullTable {
						_ = c.QueryParams()
					} else {
						_ = c.QueryParam("tenant")
					}
					return next(c)
				}
			})
			e.Use(func(next HandlerFunc) HandlerFunc {
				return func(c *Context) error {
					c.SetRequest(httptest.NewRequest(http.MethodGet, "/rewritten?tenant=rewritten", nil))
					return next(c)
				}
			})
			e.GET("/original", func(c *Context) error {
				return c.String(http.StatusOK, c.QueryParam("tenant"))
			})

			recorder := httptest.NewRecorder()
			e.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/original?tenant=original", nil))

			assert.Equal(t, http.StatusOK, recorder.Code)
			assert.Equal(t, "rewritten", recorder.Body.String())
		})
	}
}

func TestParameterEmptyAndMissingKeepLegacyDefaults(t *testing.T) {
	e := New()

	t.Run("path explicit empty is present for ParamOr", func(t *testing.T) {
		c := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), nil)
		c.SetPathValues(PathValues{{Name: "tenant", Value: ""}})

		assert.Equal(t, "", c.ParamOr("tenant", "default"))
		assert.Equal(t, "default", c.ParamOr("missing", "default"))
		value, err := PathParam[string](c, "tenant")
		assert.NoError(t, err)
		assert.Equal(t, "", value)
		_, err = PathParam[string](c, "missing")
		assert.ErrorIs(t, err, ErrNonExistentKey)
	})

	t.Run("query empty and missing both use QueryParamOr default", func(t *testing.T) {
		for _, target := range []string{"/?tenant=", "/?tenant", "/"} {
			c := e.NewContext(httptest.NewRequest(http.MethodGet, target, nil), nil)

			assert.Equal(t, "", c.QueryParam("tenant"))
			assert.Equal(t, "default", c.QueryParamOr("tenant", "default"))

			value, err := QueryParam[string](c, "tenant")
			if target == "/" {
				assert.ErrorIs(t, err, ErrNonExistentKey)
				assert.Equal(t, "", value)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, "", value)
			}
		}
	})

	t.Run("form explicit empty and missing use FormValueOr default", func(t *testing.T) {
		formCases := []struct {
			name        string
			target      string
			body        string
			contentType string
			present     bool
		}{
			{name: "urlencoded explicit empty", target: "/", body: "tenant=", contentType: MIMEApplicationForm, present: true},
			{name: "urlencoded missing", target: "/", body: "other=value", contentType: MIMEApplicationForm, present: false},
			{name: "query only explicit empty", target: "/?tenant=", present: true},
		}

		for _, tc := range formCases {
			t.Run(tc.name, func(t *testing.T) {
				var bodyReader io.Reader
				if tc.body != "" {
					bodyReader = strings.NewReader(tc.body)
				}
				req := httptest.NewRequest(http.MethodPost, tc.target, bodyReader)
				if tc.contentType != "" {
					req.Header.Set(HeaderContentType, tc.contentType)
				}
				c := e.NewContext(req, nil)

				assert.Equal(t, "", c.FormValue("tenant"))
				assert.Equal(t, "default", c.FormValueOr("tenant", "default"))

				value, err := FormValue[string](c, "tenant")
				if tc.present {
					assert.NoError(t, err)
					assert.Equal(t, "", value)
				} else {
					assert.ErrorIs(t, err, ErrNonExistentKey)
					assert.Equal(t, "", value)
				}
			})
		}
	})
}

func TestContextQueryParamFastPathHasNoAllocations(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?id=42&name=Jon&lang=en&page=2", nil)
	c := New().NewContext(req, nil)

	allocs := testing.AllocsPerRun(100, func() {
		_ = c.QueryParam("name")
	})
	assert.Zero(t, allocs)
}

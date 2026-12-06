// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: © 2015 LabStack LLC and Echo contributors

package echo

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRouterWildcardMethodNotAllowedKeepsCandidateParams(t *testing.T) {
	for _, wildcardFirst := range []bool{false, true} {
		name := "member route first"
		if wildcardFirst {
			name = "wildcard route first"
		}
		t.Run(name, func(t *testing.T) {
			e := New()
			member := func(c *Context) error { return c.NoContent(http.StatusOK) }
			download := func(c *Context) error { return c.NoContent(http.StatusOK) }
			if wildcardFirst {
				e.GET("/projects/:project/files/*", download)
				e.GET("/projects/:project/members", member)
				e.POST("/projects/:project/members", member)
			} else {
				e.GET("/projects/:project/members", member)
				e.POST("/projects/:project/members", member)
				e.GET("/projects/:project/files/*", download)
			}

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPut, "/projects/alpha/files/a/b/c", nil)
			c := e.NewContext(req, rec)
			handler := e.router.Route(c)
			err := handler(c)

			assert.ErrorIs(t, err, ErrMethodNotAllowed)
			assert.Equal(t, "/projects/:project/files/*", c.Path())
			assert.Equal(t, "alpha", c.Param("project"))
			assert.Equal(t, "a/b/c", c.Param("*"))
			assert.Equal(t, "OPTIONS, GET", rec.Header().Get(HeaderAllow))
		})
	}
}

func TestRouterInlineVerbWildcardMethodNotAllowedKeepsCandidateParams(t *testing.T) {
	e := New()
	e.GET(`/files/:name\:download/*`, func(c *Context) error {
		return c.NoContent(http.StatusOK)
	})
	e.POST("/files/:name/members", func(c *Context) error {
		return c.NoContent(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/files/a:download/b/c/d", nil)
	c := e.NewContext(req, rec)
	handler := e.router.Route(c)
	err := handler(c)

	assert.ErrorIs(t, err, ErrMethodNotAllowed)
	assert.Equal(t, `/files/:name\:download/*`, c.Path())
	assert.Equal(t, "a", c.Param("name"))
	assert.Equal(t, "b/c/d", c.Param("*"))
	assert.Equal(t, "OPTIONS, GET", rec.Header().Get(HeaderAllow))
}

func TestRouterInlineVerbRetryKeepsWildcardDepth(t *testing.T) {
	e := New()
	e.POST(`/r/:a\:x/:b\:y/*`, func(c *Context) error {
		return c.NoContent(http.StatusOK)
	})
	e.GET("/r/:a/:b/*", func(c *Context) error {
		return c.String(http.StatusOK, c.Param("a")+"|"+c.Param("b")+"|"+c.Param("*"))
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/r/p:x/q:y/z/w", nil)
	e.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "p:x|q:y|z/w", rec.Body.String())
}

func TestRouterStaticRouteBeforeWildcardWins(t *testing.T) {
	for _, staticFirst := range []bool{false, true} {
		name := "wildcard route first"
		if staticFirst {
			name = "static route first"
		}
		t.Run(name, func(t *testing.T) {
			e := New()
			static := func(c *Context) error {
				return c.String(http.StatusOK, "static:"+c.Param("project"))
			}
			wildcard := func(c *Context) error {
				return c.String(http.StatusOK, "wildcard:"+c.Param("*"))
			}
			if staticFirst {
				e.GET("/projects/:project/files/index.html", static)
				e.GET("/projects/:project/files/*", wildcard)
			} else {
				e.GET("/projects/:project/files/*", wildcard)
				e.GET("/projects/:project/files/index.html", static)
			}

			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/projects/alpha/files/index.html", nil))
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "static:alpha", rec.Body.String())

			rec = httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/projects/alpha/files/a/b/c", nil))
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "wildcard:a/b/c", rec.Body.String())
		})
	}
}

package main

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/leobsst/frankenmanager/internal/s3policy"
)

// Garage has no bucket policies: the gateway answers GetBucketPolicy,
// PutBucketPolicy and DeleteBucketPolicy itself, keeps the policy in the
// store and evaluates it for the anonymous requests (see serveAnonymous).
// Changing it takes the owner permission on the bucket, as the website
// access.

// ownerOnly is the permission of the policy requests.
func ownerOnly(p Perms) bool { return p.Owner }

// servePolicy answers the ?policy requests on a bucket.
func (g *Gateway) servePolicy(w http.ResponseWriter, r *http.Request, t target) {
	body, ok := readBody(w, r, t)
	if !ok {
		return
	}
	bucket, ok := g.authorizeBucket(w, r, t, body, ownerOnly)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		policy, err := g.store.Policy(bucket.ID)
		switch {
		case err != nil:
			log.Printf("policy of %s: %v", t.bucket, err)
			writeError(w, r, http.StatusInternalServerError, "InternalError", "The bucket policy could not be read.", t.resource())
		case policy == nil:
			writeError(w, r, http.StatusNotFound, "NoSuchBucketPolicy", "The bucket policy does not exist.", t.resource())
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(len(policy)))
			_, _ = w.Write(policy)
		}
	case http.MethodPut:
		decoded, err := decodedBody(r, body)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "MalformedPolicy", "The policy could not be read.", t.resource())
			return
		}
		decoded = bytes.TrimSpace(decoded)
		if _, err := s3policy.Parse(decoded, t.bucket); err != nil {
			writeError(w, r, http.StatusBadRequest, "MalformedPolicy", "Policy has an invalid statement: "+err.Error(), t.resource())
			return
		}
		if err := g.store.SetPolicy(bucket.ID, decoded); err != nil {
			log.Printf("policy of %s: %v", t.bucket, err)
			writeError(w, r, http.StatusInternalServerError, "InternalError", "The bucket policy could not be saved.", t.resource())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		if err := g.store.SetPolicy(bucket.ID, nil); err != nil {
			log.Printf("policy of %s: %v", t.bucket, err)
			writeError(w, r, http.StatusInternalServerError, "InternalError", "The bucket policy could not be deleted.", t.resource())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, r, http.StatusMethodNotAllowed, "MethodNotAllowed", "The method is not allowed on the bucket policy.", t.resource())
	}
}

// errPolicy is a stored policy that cannot be read: the anonymous
// requests of its bucket are denied rather than served without it.
var errPolicy = errors.New("unreadable bucket policy")

// policy returns the policy of a bucket, empty when it has none.
func (g *Gateway) policy(bucketID, bucket string) (s3policy.Policy, error) {
	data, err := g.store.Policy(bucketID)
	if err != nil || data == nil {
		return s3policy.Policy{}, err
	}
	p, err := s3policy.Parse(data, bucket)
	if err != nil {
		return p, errors.Join(errPolicy, err)
	}
	return p, nil
}

// listParams are the query parameters of ListObjects and ListObjectsV2:
// an anonymous request on a bucket with any other one (a subresource as
// ?acl or ?uploads) is not a listing.
var listParams = map[string]bool{
	"list-type": true, "prefix": true, "delimiter": true, "max-keys": true, "continuation-token": true,
	"start-after": true, "marker": true, "encoding-type": true, "fetch-owner": true,
}

// listQuery returns the query of an anonymous listing, false when it asks
// for something else.
func listQuery(q url.Values) (url.Values, bool) {
	for name := range q {
		if !listParams[name] {
			return nil, false
		}
	}
	return q, true
}

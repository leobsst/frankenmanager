package buckets

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/s3"
	"github.com/leobsst/frankenmanager/internal/i18n"
	"github.com/leobsst/frankenmanager/internal/s3policy"
)

// ObjectInfo is an object of a bucket as the dashboard shows it.
type ObjectInfo struct {
	s3.Object
	// Public tells that everyone reads it: its ACL, the bucket policy, or
	// a public bucket
	Public bool `json:"public"`
	// PublicVia is what makes it public: "bucket", "policy" or "acl"
	PublicVia string `json:"public_via,omitempty"`
	// URL is where everyone reads it, public objects only
	URL string `json:"url,omitempty"`
}

// PublicFolder is a folder everyone reads through the bucket policy.
type PublicFolder struct {
	Prefix string `json:"prefix"`
	// Rule tells that it has its own rule (SetFolderPublic removes it),
	// false when a broader statement covers it
	Rule bool `json:"rule"`
}

// ObjectPage is a page of a bucket, one folder deep.
type ObjectPage struct {
	Bucket        string         `json:"bucket"`
	Prefix        string         `json:"prefix"`
	Folders       []string       `json:"folders"`
	PublicFolders []PublicFolder `json:"public_folders"`
	Objects       []ObjectInfo   `json:"objects"`
	NextToken     string         `json:"next_token,omitempty"`
}

// policy reads the policy of a bucket from the ACL store. One that
// cannot be read denies everything, as the gateway does.
func (s *Service) policy(b s3.Bucket) s3policy.Policy {
	p, err := s3.BucketPolicy(s.objectsDir(), b.ID, b.Name())
	if err != nil {
		s.Log.Warning(i18n.Tf("The policy of bucket '%s' cannot be read: %s", b.Name(), err))
		return s3policy.Policy{Statement: []s3policy.Statement{{Effect: "Deny", Principal: "*",
			Action: s3policy.List{"*"}, Resource: s3policy.List{s3policy.BucketARN(b.Name()) + "*"}}}}
	}
	return p
}

// info returns an object with its visibility, as the gateway decides it
// for the anonymous requests: a Deny of the policy first, then the public
// bucket, the policy and the ACL.
func (s *Service) info(b s3.Bucket, p s3policy.Policy, o s3.Object) ObjectInfo {
	info := ObjectInfo{Object: o}
	switch effect := p.Eval(s3policy.GetObject, s3policy.ObjectARN(b.Name(), o.Key)); {
	case effect == s3policy.Deny:
	case b.WebsiteAccess:
		info.PublicVia = "bucket"
	case effect == s3policy.Allow:
		info.PublicVia = "policy"
	case s3.ObjectPublic(s.objectsDir(), b.ID, o.Key):
		info.PublicVia = "acl"
	}
	if info.Public = info.PublicVia != ""; info.Public {
		info.URL = s3.PublicObjectURL(b.Name(), o.Key)
	}
	return info
}

// objects returns the S3 client of the global key.
func (s *Service) objects() *s3.Objects { return s3.NewObjects(s.Env) }

// bucket returns the bucket called name, an error when it does not exist.
func (s *Service) bucket(ctx context.Context, name string) (s3.Bucket, error) {
	b, err := s.Garage.BucketInfo(ctx, name)
	if s3.IsNotFound(err) {
		return b, i18n.Errorf("Bucket '%s' does not exist.", name)
	}
	return b, err
}

// Objects returns a page of the objects of bucket under prefix, with
// their visibility. token continues a previous page.
func (s *Service) Objects(ctx context.Context, bucket, prefix, token string) (ObjectPage, error) {
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return ObjectPage{}, err
	}
	l, err := s.objects().List(ctx, bucket, prefix, token, 1000)
	if err != nil {
		return ObjectPage{}, err
	}
	page := ObjectPage{Bucket: bucket, Prefix: l.Prefix, Folders: l.Folders, PublicFolders: []PublicFolder{},
		Objects: []ObjectInfo{}, NextToken: l.NextToken}
	p := s.policy(b)
	for _, f := range l.Folders {
		if p.FolderPublic(bucket, f) {
			page.PublicFolders = append(page.PublicFolders, PublicFolder{Prefix: f, Rule: p.HasFolderRule(bucket, f)})
		}
	}
	for _, o := range l.Objects {
		page.Objects = append(page.Objects, s.info(b, p, o))
	}
	return page, nil
}

// checkKey refuses an empty object key or one with a path trick: a leading
// "/", a "." or ".." segment, or an empty segment ("a//b"). Clients and
// backends normalize such paths differently (another object, a parent
// directory on a device). A trailing "/" (folder marker) stays valid.
func checkKey(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || len(key) > 1024 {
		return i18n.Errorf("Invalid object key '%s'.", key)
	}
	segments := strings.Split(key, "/")
	for i, seg := range segments {
		if seg == "." || seg == ".." || (seg == "" && i < len(segments)-1) {
			return i18n.Errorf("Invalid object key '%s'.", key)
		}
	}
	return nil
}

// Upload stores an object, private unless public.
func (s *Service) Upload(ctx context.Context, bucket, key, contentType string, body io.Reader, size int64, public bool) (ObjectInfo, error) {
	if err := checkKey(key); err != nil {
		return ObjectInfo{}, err
	}
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return ObjectInfo{}, err
	}
	if err := s.objects().Upload(ctx, bucket, key, contentType, body, size, public); err != nil {
		return ObjectInfo{}, err
	}
	s.Log.Success(i18n.Tf("Uploaded %s to %s.", key, bucket))
	return s.info(b, s.policy(b), s3.Object{Key: key, Size: size, LastModified: time.Now().UTC()}), nil
}

// DeleteObjects deletes objects of bucket. The keys travel in the request
// body, never in a path: an object with a path trick in its key (refused
// everywhere else) can still be removed.
func (s *Service) DeleteObjects(ctx context.Context, bucket string, keys []string) error {
	for _, k := range keys {
		if k == "" || len(k) > 1024 {
			return i18n.Errorf("Invalid object key '%s'.", k)
		}
	}
	if _, err := s.bucket(ctx, bucket); err != nil {
		return err
	}
	if err := s.objects().Delete(ctx, bucket, keys); err != nil {
		return err
	}
	s.Log.Success(i18n.Tf("Deleted %d object(s) from %s.", len(keys), bucket))
	return nil
}

// SetObjectsPublic makes objects public-read or private.
func (s *Service) SetObjectsPublic(ctx context.Context, bucket string, keys []string, public bool) error {
	for _, k := range keys {
		if err := checkKey(k); err != nil {
			return err
		}
	}
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return err
	}
	o := s.objects()
	for _, k := range keys {
		if err := o.SetPublic(ctx, bucket, k, public); err != nil {
			return err
		}
	}
	if !public {
		p := s.policy(b)
		for _, k := range keys {
			if info := s.info(b, p, s3.Object{Key: k}); info.PublicVia == "bucket" || info.PublicVia == "policy" {
				s.warnStillPublic(b, p, k)
				break
			}
		}
	}
	return nil
}

// checkPrefix refuses a folder that is not a valid key ending with "/".
func checkPrefix(prefix string) error {
	if !strings.HasSuffix(prefix, "/") {
		return i18n.Errorf("Invalid folder '%s': it must end with '/'.", prefix)
	}
	return checkKey(prefix)
}

// SetPrefixPublic gives the public-read or private ACL to every object
// under prefix, the subfolders included. It returns their number. The
// objects stored there later keep their own ACL: SetFolderPublic is the
// rule that covers them too.
func (s *Service) SetPrefixPublic(ctx context.Context, bucket, prefix string, public bool) (int, error) {
	if err := checkPrefix(prefix); err != nil {
		return 0, err
	}
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return 0, err
	}
	o := s.objects()
	n := 0
	err = o.Keys(ctx, bucket, prefix, func(keys []string) error {
		for _, k := range keys {
			if checkKey(k) != nil {
				// A key with a path trick: no ACL request can name it
				continue
			}
			if err := o.SetPublic(ctx, bucket, k, public); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	if err != nil {
		return n, err
	}
	if public {
		s.Log.Success(i18n.Tn(n, "%d object of %s is public.", "%d objects of %s are public.", n, bucket+"/"+prefix))
	} else {
		s.Log.Success(i18n.Tn(n, "%d object of %s is private.", "%d objects of %s are private.", n, bucket+"/"+prefix))
		s.warnStillPublic(b, s.policy(b), prefix)
	}
	return n, nil
}

// SetFolderPublic adds to the bucket policy the rule that lets everyone
// read the objects under prefix, the ones stored later included, or
// removes it.
func (s *Service) SetFolderPublic(ctx context.Context, bucket, prefix string, public bool) error {
	if err := checkPrefix(prefix); err != nil {
		return err
	}
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return err
	}
	o := s.objects()
	// The gateway's copy, not the file: the one it evaluates
	data, err := o.Policy(ctx, bucket)
	if err != nil {
		return err
	}
	var p s3policy.Policy
	if data != nil {
		if p, err = s3policy.Parse(data, bucket); err != nil {
			return i18n.Errorf("Invalid bucket policy: %s", err)
		}
	}
	p.SetFolderPublic(bucket, prefix, public)
	if err := s.savePolicy(ctx, o, bucket, p); err != nil {
		return err
	}
	if public {
		s.Log.Success(i18n.Tf("Folder %s is public: %s", bucket+"/"+prefix, s3.PublicObjectURL(bucket, prefix)+"<key>"))
		if !p.FolderPublic(bucket, prefix) {
			s.Log.Warning(i18n.Tf("A Deny statement of the policy of %s still keeps some objects of %s private.", bucket, prefix))
		}
	} else {
		s.Log.Success(i18n.Tf("Folder %s has no public rule anymore.", bucket+"/"+prefix))
		s.warnStillPublic(b, p, prefix)
	}
	return nil
}

// warnStillPublic explains why the objects of a folder (or an object,
// prefix its key) made private may stay readable by everyone.
func (s *Service) warnStillPublic(b s3.Bucket, p s3policy.Policy, prefix string) {
	switch {
	case b.WebsiteAccess:
		s.Log.Warning(i18n.Tf("Bucket '%s' is public: its objects stay readable by everyone.", b.Name()))
	case p.FolderPublic(b.Name(), prefix) || p.Eval(s3policy.GetObject, s3policy.ObjectARN(b.Name(), prefix)) == s3policy.Allow:
		s.Log.Warning(i18n.Tf("The policy of bucket '%s' still makes %s public: edit it to change that.", b.Name(), prefix))
	}
}

// savePolicy writes a policy, or deletes it when it has no statement left.
func (s *Service) savePolicy(ctx context.Context, o *s3.Objects, bucket string, p s3policy.Policy) error {
	if len(p.Statement) == 0 {
		return o.DeletePolicy(ctx, bucket)
	}
	data, err := p.Marshal()
	if err != nil {
		return err
	}
	return o.PutPolicy(ctx, bucket, data)
}

// Policy returns the policy of a bucket as written, "" when it has none.
func (s *Service) Policy(ctx context.Context, bucket string) (string, error) {
	if _, err := s.bucket(ctx, bucket); err != nil {
		return "", err
	}
	data, err := s.objects().Policy(ctx, bucket)
	return string(data), err
}

// SetPolicy replaces the policy of a bucket, or deletes it when text is
// blank.
func (s *Service) SetPolicy(ctx context.Context, bucket, text string) error {
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return err
	}
	o := s.objects()
	text = strings.TrimSpace(text)
	if text == "" {
		if err := o.DeletePolicy(ctx, bucket); err != nil {
			return err
		}
		s.Log.Success(i18n.Tf("Bucket %s has no policy anymore.", bucket))
		return nil
	}
	p, err := s3policy.Parse([]byte(text), bucket)
	if err != nil {
		return i18n.Errorf("Invalid bucket policy: %s", err)
	}
	if err := o.PutPolicy(ctx, bucket, []byte(text)); err != nil {
		return err
	}
	s.Log.Success(i18n.Tf("Policy of bucket %s saved.", bucket))
	if b.WebsiteAccess {
		s.Log.Info(i18n.Tf("Bucket '%s' is public: only the Deny statements of its policy change what everyone reads.", bucket))
	}
	if p.Eval(s3policy.ListBucket, s3policy.BucketARN(bucket)) == s3policy.Allow {
		s.Log.Warning(i18n.Tf("Anyone can list the objects of bucket '%s'.", bucket))
	}
	return nil
}

// Link is where an object can be read: its public URL, or a temporary
// presigned one for a private object.
type Link struct {
	URL       string     `json:"url"`
	Public    bool       `json:"public"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// MaxLinkDuration is the longest validity of a temporary link (the limit
// of SigV4).
const MaxLinkDuration = 7 * 24 * time.Hour

// ObjectLink returns the link of an object; expires is the validity of a
// temporary link.
func (s *Service) ObjectLink(ctx context.Context, bucket, key string, expires time.Duration) (Link, error) {
	if err := checkKey(key); err != nil {
		return Link{}, err
	}
	b, err := s.bucket(ctx, bucket)
	if err != nil {
		return Link{}, err
	}
	if info := s.info(b, s.policy(b), s3.Object{Key: key}); info.Public {
		return Link{URL: info.URL, Public: true}, nil
	}
	if expires <= 0 || expires > MaxLinkDuration {
		expires = time.Hour
	}
	o := s.objects()
	at := o.Now().Add(expires).UTC()
	return Link{URL: o.PresignedURL(bucket, key, expires), ExpiresAt: &at}, nil
}

// Download opens an object to send it; the caller closes the body.
func (s *Service) Download(ctx context.Context, bucket, key string) (*http.Response, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	return s.objects().Download(ctx, bucket, key)
}

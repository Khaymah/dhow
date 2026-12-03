package main

import (
	"context"
	"crypto/ed25519"
	"crypto/hpke"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/Khaymah/dhow/internal/runnersig"
	runnerv1 "github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1"
	"github.com/Khaymah/dhow/packages/proto/gen/go/dhow/runner/v1/runnerv1connect"
)

const (
	runnerAPIPrefix   = "/runner-api"
	protocolHeader    = "Dhow-Protocol"
	protocolVersion   = "1"
	versionHeader     = "Dhow-Runner-Version"
	fakeRunnerVersion = "dev"
	tokenPrefix       = "dhow_rat_"
	rpcTimeout        = 15 * time.Second
	renewMargin       = 30 * time.Second
	leaseWaitSeconds  = 10
	leasePollSlack    = 10 * time.Second
)

type runnerClients struct {
	registration runnerv1connect.RegistrationServiceClient
	auth         runnerv1connect.AuthServiceClient
	lease        runnerv1connect.LeaseServiceClient
}

func newRunnerClients(hc *http.Client, base string) runnerClients {
	headers := connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set(protocolHeader, protocolVersion)
			req.Header().Set(versionHeader, fakeRunnerVersion)
			return next(ctx, req)
		}
	}))
	prefix := base + runnerAPIPrefix
	return runnerClients{
		registration: runnerv1connect.NewRegistrationServiceClient(hc, prefix, headers),
		auth:         runnerv1connect.NewAuthServiceClient(hc, prefix, headers),
		lease:        runnerv1connect.NewLeaseServiceClient(hc, prefix, headers),
	}
}

type fakeRunner struct {
	clients    runnerClients
	origin     string
	id         string
	signing    ed25519.PrivateKey
	serverKey  ed25519.PublicKey
	keyVersion int32
	mu         sync.Mutex
	token      string
	renewAt    time.Time
}

func registerFakeRunner(ctx context.Context, clients runnerClients, origin, token, name string) (*fakeRunner, error) {
	_, signing, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	enc, err := hpke.MLKEM768X25519().GenerateKey()
	if err != nil {
		return nil, err
	}
	pub, ok := signing.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("the signing key has no public half")
	}
	encPub := enc.PublicKey().Bytes()
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	res, err := clients.registration.Register(ctx, connect.NewRequest(&runnerv1.RegisterRequest{
		Token: token, Name: name, Os: "linux", Arch: "amd64", Version: fakeRunnerVersion,
		IsolationLevels: []runnerv1.Isolation{runnerv1.Isolation_ISOLATION_CONTAINER}, Capacity: 1,
		SigningPublicKey: pub, EncryptionPublicKey: encPub,
		Proof: ed25519.Sign(signing, runnersig.RegisterMessage(origin, pub, encPub)),
	}))
	if err != nil {
		return nil, fmt.Errorf("register %s: %w", name, err)
	}
	return &fakeRunner{
		clients: clients, origin: origin, id: res.Msg.GetRunnerId(), signing: signing,
		serverKey: ed25519.PublicKey(res.Msg.GetServerSigningPublicKey()), keyVersion: res.Msg.GetServerKeyVersion(),
	}, nil
}

func (r *fakeRunner) bearer(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.token != "" && time.Now().Before(r.renewAt) {
		return r.token, nil
	}
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	ref := &runnerv1.RunnerRef{RunnerId: r.id}
	ch, err := r.clients.auth.Challenge(ctx, connect.NewRequest(&runnerv1.ChallengeRequest{Runner: ref}))
	if err != nil {
		return "", err
	}
	issued := ch.Msg.GetChallenge()
	signature := ed25519.Sign(r.signing, runnersig.AuthMessage(r.origin, r.keyVersion, issued.GetChallengeBytes()))
	res, err := r.clients.auth.Authenticate(ctx, connect.NewRequest(&runnerv1.AuthenticateRequest{Runner: ref, Challenge: issued, Signature: signature}))
	if err != nil {
		return "", err
	}
	lifetime := time.Duration(res.Msg.GetExpiresInSeconds()) * time.Second
	r.token = res.Msg.GetAccessToken()
	r.renewAt = time.Now().Add(max(lifetime-renewMargin, lifetime/2))
	return r.token, nil
}

func authorized[T any](ctx context.Context, r *fakeRunner, msg *T) (*connect.Request[T], error) {
	token, err := r.bearer(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer "+token)
	return req, nil
}

type grant struct {
	JobID     string
	Ref       *runnerv1.LeaseRef
	AttemptID string
	Bytes     []byte
	Signed    bool
}

func (r *fakeRunner) Lease(ctx context.Context, wait int32) (*grant, error) {
	req, err := authorized(ctx, r, &runnerv1.LeaseRequest{FreeSlots: 1, WaitSeconds: wait})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(wait)*time.Second+leasePollSlack)
	defer cancel()
	res, err := r.clients.lease.Lease(ctx, req)
	if err != nil {
		return nil, err
	}
	signed := res.Msg.GetGrant()
	if signed == nil || len(signed.GetGrantBytes()) == 0 {
		return nil, nil
	}
	var g runnerv1.LeaseGrant
	if err := proto.Unmarshal(signed.GetGrantBytes(), &g); err != nil {
		return nil, fmt.Errorf("decode a lease grant: %w", err)
	}
	return &grant{
		JobID: g.GetJobId(), AttemptID: g.GetAttemptId(), Bytes: signed.GetGrantBytes(),
		Ref:    &runnerv1.LeaseRef{LeaseId: g.GetLeaseId(), FencingToken: g.GetFencingToken()},
		Signed: runnersig.Verify(r.serverKey, runnersig.GrantMessage(signed.GetGrantBytes()), signed.GetSignature()),
	}, nil
}

func (r *fakeRunner) Finish(ctx context.Context, g *grant) error {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	proof := ed25519.Sign(r.signing, runnersig.StartMessage(g.Ref.GetLeaseId(), g.Ref.GetFencingToken(), runnersig.GrantDigest(g.Bytes)))
	start, err := authorized(ctx, r, &runnerv1.StartRequest{Lease: g.Ref, PopSignature: proof})
	if err != nil {
		return err
	}
	if _, err := r.clients.lease.Start(ctx, start); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	result := runnerv1.AttemptResult_ATTEMPT_RESULT_SUCCEEDED
	digest := runnersig.CompletionDigest(g.AttemptID, g.Ref.GetFencingToken(), int32(result), 0, 0)
	done, err := authorized(ctx, r, &runnerv1.CompleteRequest{Lease: g.Ref, Result: result, Digest: digest})
	if err != nil {
		return err
	}
	if _, err := r.clients.lease.Complete(ctx, done); err != nil {
		return fmt.Errorf("complete: %w", err)
	}
	return nil
}

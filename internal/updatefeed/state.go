package updatefeed

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

const MinStateKeyBytes = 32

type sealedState struct {
	Body []byte
	Mac  []byte
}

func stateMac(key, body []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return mac.Sum(nil)
}

func (s State) Encode(key []byte) ([]byte, error) {
	if len(key) < MinStateKeyBytes {
		return nil, fmt.Errorf("%w: the state key needs at least %d bytes", ErrMalformed, MinStateKeyBytes)
	}
	s.Version = StateVersion
	body, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("encode the state: %w", err)
	}
	return json.Marshal(sealedState{Body: body, Mac: stateMac(key, body)})
}

func DecodeState(data, key []byte) (State, error) {
	if len(key) < MinStateKeyBytes {
		return State{}, fmt.Errorf("%w: the state key needs at least %d bytes", ErrMalformed, MinStateKeyBytes)
	}
	var sealed sealedState
	if err := json.Unmarshal(data, &sealed); err != nil {
		return State{}, fmt.Errorf("%w: the stored state is not readable", ErrMalformed)
	}
	if !hmac.Equal(sealed.Mac, stateMac(key, sealed.Body)) {
		return State{}, fmt.Errorf("%w: the stored state does not carry a valid MAC", ErrSignatureInvalid)
	}
	var state State
	if err := json.Unmarshal(sealed.Body, &state); err != nil {
		return State{}, fmt.Errorf("%w: the stored state is not readable", ErrMalformed)
	}
	if state.Version != StateVersion {
		return State{}, fmt.Errorf("%w: the stored state has version %d", ErrMalformed, state.Version)
	}
	return state, nil
}

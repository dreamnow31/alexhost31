package regionagent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	trafficOutboxVersion = 1
	maxTrafficOutboxBytes = 8 << 20
)

var (
	ErrTrafficOutboxInvalid = errors.New("invalid traffic outbox state")
	ErrTrafficOutboxRollback = errors.New("regional cumulative traffic counters moved backwards")
)

type TrafficObservation struct {
	RemoteAccountRef string
	TrafficSessionID string
	CounterGeneration int64
	UploadedBytes int64
	DownloadedBytes int64
	ObservedAt time.Time
	Finalized bool
}

type TrafficSnapshot struct {
	RemoteAccountRef string `json:"remote_account_ref"`
	TrafficSessionID string `json:"traffic_session_id"`
	CounterGeneration int64 `json:"counter_generation"`
	Sequence int64 `json:"sequence"`
	UploadedBytes int64 `json:"uploaded_bytes"`
	DownloadedBytes int64 `json:"downloaded_bytes"`
	ObservedAt time.Time `json:"observed_at"`
	Finalized bool `json:"-"`
}

type trafficOutboxStream struct {
	RemoteAccountRef string `json:"remote_account_ref"`
	TrafficSessionID string `json:"traffic_session_id"`
	CounterGeneration int64 `json:"counter_generation"`
	Sequence int64 `json:"sequence"`
	UploadedBytes int64 `json:"uploaded_bytes"`
	DownloadedBytes int64 `json:"downloaded_bytes"`
	Pending *TrafficSnapshot `json:"pending,omitempty"`
	Finalized bool `json:"finalized,omitempty"`
}

type trafficOutboxDiskState struct {
	Version int `json:"version"`
	Streams map[string]trafficOutboxStream `json:"streams"`
	Checksum string `json:"checksum,omitempty"`
}

type TrafficOutbox struct {
	mu sync.Mutex
	path string
	state trafficOutboxDiskState
}

func OpenTrafficOutbox(path string) (*TrafficOutbox, error) {
	path = strings.TrimSpace(path)
	if path == "" { return nil, errors.New("traffic outbox path is required") }
	dir := filepath.Dir(path)
	if err := ensureTrafficOutboxDirectory(dir); err != nil { return nil, err }
	outbox := &TrafficOutbox{path:path,state:trafficOutboxDiskState{Version:trafficOutboxVersion,Streams:make(map[string]trafficOutboxStream)}}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if err := outbox.persistLocked(); err != nil { return nil, fmt.Errorf("initialize traffic outbox: %w",err) }
		return outbox,nil
	}
	if err != nil { return nil, fmt.Errorf("inspect traffic outbox: %w",err) }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > maxTrafficOutboxBytes {
		return nil, ErrTrafficOutboxInvalid
	}
	file, err := os.Open(path)
	if err != nil { return nil, fmt.Errorf("open traffic outbox: %w",err) }
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file,maxTrafficOutboxBytes+1))
	if err != nil { return nil, fmt.Errorf("read traffic outbox: %w",err) }
	if len(data)==0 || len(data)>maxTrafficOutboxBytes { return nil,ErrTrafficOutboxInvalid }
	decoder:=json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&outbox.state);err!=nil{return nil,fmt.Errorf("decode traffic outbox: %w",err)}
	var trailing any
	if err:=decoder.Decode(&trailing);err!=io.EOF{return nil,ErrTrafficOutboxInvalid}
	if err:=validateTrafficOutboxState(outbox.state);err!=nil{return nil,err}
	legacyChecksum := outbox.state.Checksum == ""
	if !legacyChecksum && outbox.state.Checksum != trafficOutboxChecksum(outbox.state) {
		return nil, ErrTrafficOutboxInvalid
	}
	for key, stream := range outbox.state.Streams {
		if stream.Pending != nil {
			pending := *stream.Pending
			pending.Finalized = stream.Finalized
			stream.Pending = &pending
			outbox.state.Streams[key] = stream
		}
	}
	if legacyChecksum {
		if err := outbox.persistLocked(); err != nil {
			return nil, fmt.Errorf("upgrade traffic outbox integrity checksum: %w", err)
		}
	}
	return outbox,nil
}

func ensureTrafficOutboxDirectory(dir string) error {
	if err:=os.MkdirAll(dir,0700);err!=nil{return err}
	info,err:=os.Lstat(dir)
	if err!=nil{return err}
	if !info.IsDir()||info.Mode()&os.ModeSymlink!=0{return ErrTrafficOutboxInvalid}
	return os.Chmod(dir,0700)
}

func validateTrafficOutboxState(state trafficOutboxDiskState) error {
	if state.Version!=trafficOutboxVersion||state.Streams==nil{return ErrTrafficOutboxInvalid}
	for key,stream:=range state.Streams {
		if key!=trafficOutboxKey(stream.RemoteAccountRef,stream.TrafficSessionID,stream.CounterGeneration)||
			!validAccountRef(stream.RemoteAccountRef)||!trafficSessionIDPattern.MatchString(stream.TrafficSessionID)||
			stream.CounterGeneration<0||stream.Sequence<1||stream.UploadedBytes<0||stream.DownloadedBytes<0 {
			return ErrTrafficOutboxInvalid
		}
		if stream.Pending!=nil {
			p:=stream.Pending
			if p.RemoteAccountRef!=stream.RemoteAccountRef||p.TrafficSessionID!=stream.TrafficSessionID||
				p.CounterGeneration!=stream.CounterGeneration||p.Sequence!=stream.Sequence||
				p.UploadedBytes!=stream.UploadedBytes||p.DownloadedBytes!=stream.DownloadedBytes||
				p.ObservedAt.IsZero() {
				return ErrTrafficOutboxInvalid
			}
		}
	}
	return nil
}

func trafficOutboxKey(accountRef,sessionID string,generation int64)string {
	return accountRef+"|"+sessionID+"|"+fmt.Sprintf("%d",generation)
}

func validateTrafficObservation(in TrafficObservation,now time.Time)error{
	if !validAccountRef(in.RemoteAccountRef)||!trafficSessionIDPattern.MatchString(in.TrafficSessionID)||
		in.CounterGeneration<0||in.UploadedBytes<0||in.DownloadedBytes<0||
		in.ObservedAt.IsZero()||in.ObservedAt.After(now.Add(5*time.Minute)){
		return ErrTrafficOutboxInvalid
	}
	return nil
}

// Observe durably records the newest cumulative snapshot for one credential
// lifecycle and reset generation. Coalescing is safe because the payload is
// cumulative; a pending older snapshot is replaced only after the new state
// has been atomically persisted.
func (o *TrafficOutbox) Observe(in TrafficObservation) (bool,error) {
	if o==nil{return false,ErrTrafficOutboxInvalid}
	if err:=validateTrafficObservation(in,time.Now().UTC());err!=nil{return false,err}
	o.mu.Lock()
	defer o.mu.Unlock()
	key:=trafficOutboxKey(in.RemoteAccountRef,in.TrafficSessionID,in.CounterGeneration)
	old,exists:=o.state.Streams[key]
	next:=old
	if !exists {
		next=trafficOutboxStream{
			RemoteAccountRef:in.RemoteAccountRef,TrafficSessionID:in.TrafficSessionID,
			CounterGeneration:in.CounterGeneration,Sequence:1,
			UploadedBytes:in.UploadedBytes,DownloadedBytes:in.DownloadedBytes,Finalized:in.Finalized,
		}
	} else {
		if in.UploadedBytes<old.UploadedBytes||in.DownloadedBytes<old.DownloadedBytes{return false,ErrTrafficOutboxRollback}
		if in.UploadedBytes==old.UploadedBytes&&in.DownloadedBytes==old.DownloadedBytes{
			if in.Finalized&&!old.Finalized {
				next.Finalized=true
				if next.Pending!=nil { pending:=*next.Pending;pending.Finalized=true;next.Pending=&pending }
				o.state.Streams[key]=next
				if err:=o.persistLocked();err!=nil{o.state.Streams[key]=old;return false,fmt.Errorf("persist finalized traffic state: %w",err)}
			}
			return false,nil
		}
		if old.Sequence==int64(^uint64(0)>>1){return false,ErrTrafficOutboxInvalid}
		next.Sequence++
		next.UploadedBytes=in.UploadedBytes
		next.DownloadedBytes=in.DownloadedBytes
		if in.Finalized { next.Finalized=true }
	}
	next.Pending=&TrafficSnapshot{
		RemoteAccountRef:in.RemoteAccountRef,TrafficSessionID:in.TrafficSessionID,
		CounterGeneration:in.CounterGeneration,Sequence:next.Sequence,
		UploadedBytes:in.UploadedBytes,DownloadedBytes:in.DownloadedBytes,ObservedAt:in.ObservedAt.UTC(),Finalized:next.Finalized,
	}
	o.state.Streams[key]=next
	if err:=o.persistLocked();err!=nil{
		if exists{o.state.Streams[key]=old}else{delete(o.state.Streams,key)}
		return false,fmt.Errorf("persist regional traffic snapshot: %w",err)
	}
	return true,nil
}

// IsAcknowledged reports whether the exact cumulative counters for this
// generation were already durably acknowledged. It lets the agent finish a
// local reset-journal cleanup if a prior process crashed after outbox ack.
func (o *TrafficOutbox) IsAcknowledged(in TrafficObservation) bool {
	if o==nil{return false}
	o.mu.Lock()
	defer o.mu.Unlock()
	stream,ok:=o.state.Streams[trafficOutboxKey(in.RemoteAccountRef,in.TrafficSessionID,in.CounterGeneration)]
	return ok&&stream.Pending==nil&&stream.UploadedBytes==in.UploadedBytes&&stream.DownloadedBytes==in.DownloadedBytes&&(!in.Finalized||stream.Finalized)
}

func (o *TrafficOutbox) Pending() []TrafficSnapshot {
	if o==nil{return nil}
	o.mu.Lock()
	defer o.mu.Unlock()
	result:=make([]TrafficSnapshot,0)
	for _,stream:=range o.state.Streams{if stream.Pending!=nil{snapshot:=*stream.Pending;snapshot.Finalized=stream.Finalized;result=append(result,snapshot)}}
	sort.Slice(result,func(i,j int)bool{
		a,b:=result[i],result[j]
		if a.RemoteAccountRef!=b.RemoteAccountRef{return a.RemoteAccountRef<b.RemoteAccountRef}
		if a.TrafficSessionID!=b.TrafficSessionID{return a.TrafficSessionID<b.TrafficSessionID}
		if a.CounterGeneration!=b.CounterGeneration{return a.CounterGeneration<b.CounterGeneration}
		return a.Sequence<b.Sequence
	})
	return result
}

// AcknowledgedFinalized returns finalized streams whose central snapshot
// was durably acknowledged but whose local cleanup may need a crash retry.
func (o *TrafficOutbox) AcknowledgedFinalized() []TrafficObservation {
	if o == nil { return nil }
	o.mu.Lock()
	defer o.mu.Unlock()
	result := make([]TrafficObservation, 0)
	for _, stream := range o.state.Streams {
		if !stream.Finalized || stream.Pending != nil { continue }
		result = append(result, TrafficObservation{
			RemoteAccountRef: stream.RemoteAccountRef,
			TrafficSessionID: stream.TrafficSessionID,
			CounterGeneration: stream.CounterGeneration,
			UploadedBytes: stream.UploadedBytes,
			DownloadedBytes: stream.DownloadedBytes,
			ObservedAt: time.Now().UTC(),
			Finalized: true,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].RemoteAccountRef != result[j].RemoteAccountRef { return result[i].RemoteAccountRef < result[j].RemoteAccountRef }
		if result[i].TrafficSessionID != result[j].TrafficSessionID { return result[i].TrafficSessionID < result[j].TrafficSessionID }
		return result[i].CounterGeneration < result[j].CounterGeneration
	})
	return result
}

// ForgetFinalized removes a fully acknowledged finalized stream after the
// local reset journal has also been cleaned up. Active generations are retained.
func (o *TrafficOutbox) ForgetFinalized(in TrafficObservation) (bool, error) {
	if o == nil || !in.Finalized { return false, ErrTrafficOutboxInvalid }
	o.mu.Lock()
	defer o.mu.Unlock()
	key := trafficOutboxKey(in.RemoteAccountRef, in.TrafficSessionID, in.CounterGeneration)
	stream, ok := o.state.Streams[key]
	if !ok || !stream.Finalized || stream.Pending != nil ||
		stream.UploadedBytes != in.UploadedBytes || stream.DownloadedBytes != in.DownloadedBytes {
		return false, nil
	}
	delete(o.state.Streams, key)
	if err := o.persistLocked(); err != nil {
		o.state.Streams[key] = stream
		return false, fmt.Errorf("persist finalized traffic stream cleanup: %w", err)
	}
	return true, nil
}

// Ack removes only the exact pending snapshot acknowledged by the central API.
// A late acknowledgement cannot delete a newer coalesced snapshot.
func (o *TrafficOutbox) Ack(snapshot TrafficSnapshot) (bool,error) {
	if o==nil{return false,ErrTrafficOutboxInvalid}
	o.mu.Lock()
	defer o.mu.Unlock()
	key:=trafficOutboxKey(snapshot.RemoteAccountRef,snapshot.TrafficSessionID,snapshot.CounterGeneration)
	stream,ok:=o.state.Streams[key]
	if !ok||stream.Pending==nil||!sameTrafficSnapshot(*stream.Pending,snapshot){return false,nil}
	stream.Pending=nil
	o.state.Streams[key]=stream
	if err:=o.persistLocked();err!=nil{
		stream.Pending=&snapshot
		o.state.Streams[key]=stream
		return false,fmt.Errorf("persist regional traffic acknowledgement: %w",err)
	}
	return true,nil
}

func sameTrafficSnapshot(a,b TrafficSnapshot)bool{
	return a.RemoteAccountRef==b.RemoteAccountRef&&a.TrafficSessionID==b.TrafficSessionID&&
		a.CounterGeneration==b.CounterGeneration&&a.Sequence==b.Sequence&&
		a.UploadedBytes==b.UploadedBytes&&a.DownloadedBytes==b.DownloadedBytes&&a.ObservedAt.Equal(b.ObservedAt)&&a.Finalized==b.Finalized
}

func trafficOutboxChecksum(state trafficOutboxDiskState) string {
	payload := struct {
		Version int `json:"version"`
		Streams map[string]trafficOutboxStream `json:"streams"`
	}{Version: state.Version, Streams: state.Streams}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (o *TrafficOutbox) persistLocked() error {
	o.state.Checksum = trafficOutboxChecksum(o.state)
	data,err:=json.MarshalIndent(o.state,"","  ")
	if err!=nil{return err}
	if len(data)>maxTrafficOutboxBytes{return ErrTrafficOutboxInvalid}
	dir:=filepath.Dir(o.path)
	tmp,err:=os.CreateTemp(dir,".traffic-outbox-*")
	if err!=nil{return err}
	tmpPath:=tmp.Name()
	defer func(){_=tmp.Close();_=os.Remove(tmpPath)}()
	if err:=tmp.Chmod(0600);err!=nil{return err}
	if _,err:=tmp.Write(data);err!=nil{return err}
	if err:=tmp.Sync();err!=nil{return err}
	if err:=tmp.Close();err!=nil{return err}
	if err:=os.Rename(tmpPath,o.path);err!=nil{return err}
	directory,err:=os.Open(dir);if err!=nil{return err}
	defer directory.Close()
	return directory.Sync()
}

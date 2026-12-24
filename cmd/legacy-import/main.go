package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"
	"wg-turn-client/internal/legacyimport"
)

func main() {
	inputPath:=flag.String("input","","path to a WDTT-Plus/TARVIS database JSON or encrypted .wdtt backup")
	outputPath:=flag.String("output","-","sanitized preview path; '-' writes JSON to stdout")
	sourceID:=flag.String("source-id","","stable source server ID, for example region-a")
	asOfValue:=flag.String("as-of","","optional RFC3339 timestamp used to evaluate expiry")
	passwordStdin:=flag.Bool("password-stdin",false,"read the encrypted TARVIS backup password from stdin")
	flag.Parse()
	if err:=runWithOptions(*inputPath,*outputPath,*sourceID,*asOfValue,*passwordStdin);err!=nil {
		fmt.Fprintln(os.Stderr,"legacy import preview:",err)
		os.Exit(1)
	}
}

func run(inputPath,outputPath,sourceID,asOfValue string) error {
	return runWithOptions(inputPath,outputPath,sourceID,asOfValue,false)
}

func runWithOptions(inputPath,outputPath,sourceID,asOfValue string,passwordStdin bool) error {
	if strings.TrimSpace(inputPath)=="" { return errors.New("--input is required") }
	identityKey:=[]byte(os.Getenv("ALEXHOST31_LEGACY_IDENTITY_KEY"))
	defer clearSensitive(identityKey)
	if len(identityKey)<32 { return errors.New("ALEXHOST31_LEGACY_IDENTITY_KEY must be set to at least 32 bytes; do not put it in the command line") }
	asOf:=time.Time{}
	if strings.TrimSpace(asOfValue)!="" {
		parsed,err:=time.Parse(time.RFC3339,asOfValue); if err!=nil { return fmt.Errorf("parse --as-of: %w",err) }
		asOf=parsed
	}
	input,err:=readInput(inputPath); if err!=nil { return err }
	defer clearSensitive(input)
	data:=input
	if legacyimport.IsEncryptedServerBackup(input) {
		password,err:=readTransferPassword(passwordStdin); if err!=nil { return err }
		database,err:=legacyimport.DecryptServerBackup(input,password)
		clearSensitive(password)
		if err!=nil { return err }
		data=database
		defer clearSensitive(data)
	}
	preview,err:=legacyimport.BuildPreview(data,legacyimport.Options{SourceID:sourceID,IdentityKey:identityKey,AsOf:asOf})
	if err!=nil { return err }
	if outputPath=="-" {
		encoder:=json.NewEncoder(os.Stdout); encoder.SetIndent("","  ")
		if err:=encoder.Encode(preview);err!=nil { return fmt.Errorf("write preview to stdout: %w",err) }
	} else if err:=writeNewPrivateFile(outputPath,preview);err!=nil { return err }
	fmt.Fprintf(os.Stderr,"Preview only: clients=%d active=%d expired=%d disabled=%d bound_devices=%d. No accounts, payments, subscriptions, or VPN access were changed.\n",
		preview.Summary.TotalClients,preview.Summary.ActiveClients,preview.Summary.ExpiredClients,preview.Summary.DisabledClients,preview.Summary.BoundDevices)
	return nil
}

func readInput(path string) ([]byte,error) {
	info,err:=os.Lstat(path); if err!=nil { return nil,fmt.Errorf("inspect input file: %w",err) }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink!=0 { return nil,errors.New("input must be a regular file, not a symlink") }
	if info.Size()<=0 || info.Size()>legacyimport.MaxDatabaseBytes { return nil,fmt.Errorf("input size must be between 1 and %d bytes",legacyimport.MaxDatabaseBytes) }
	file,err:=os.Open(path); if err!=nil { return nil,fmt.Errorf("open input file: %w",err) }
	defer file.Close()
	data,err:=io.ReadAll(io.LimitReader(file,legacyimport.MaxDatabaseBytes+1))
	if err!=nil { return nil,fmt.Errorf("read input file: %w",err) }
	if len(data)==0 || len(data)>legacyimport.MaxDatabaseBytes { return nil,errors.New("input file size is outside the supported range") }
	return data,nil
}

func writeNewPrivateFile(path string,value any) error {
	dir:=filepath.Dir(path)
	info,err:=os.Lstat(dir); if err!=nil { return fmt.Errorf("inspect output directory: %w",err) }
	if !info.IsDir() || info.Mode()&os.ModeSymlink!=0 { return errors.New("output parent must be a real directory, not a symlink") }
	file,err:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
	if err!=nil { return fmt.Errorf("create private preview without overwriting an existing file: %w",err) }
	removeOnError:=true
	defer func(){ if removeOnError { _=os.Remove(path) } }()
	encoder:=json.NewEncoder(file); encoder.SetIndent("","  ")
	if err:=encoder.Encode(value);err!=nil { _=file.Close(); return fmt.Errorf("encode preview: %w",err) }
	if err:=file.Sync();err!=nil { _=file.Close(); return fmt.Errorf("sync preview: %w",err) }
	if err:=file.Close();err!=nil { return fmt.Errorf("close preview: %w",err) }
	removeOnError=false
	return nil
}


func readTransferPassword(fromStdin bool) ([]byte,error) {
	if fromStdin {
		reader:=bufio.NewReader(io.LimitReader(os.Stdin,4097))
		value,err:=reader.ReadString('\n')
		if err!=nil && err!=io.EOF { return nil,fmt.Errorf("read backup password: %w",err) }
		value=strings.TrimSuffix(value,"\n")
		value=strings.TrimSuffix(value,"\r")
		if len(value)==0 || len(value)>4096 { return nil,errors.New("backup password must contain 1-4096 bytes") }
		return []byte(value),nil
	}
	fd:=int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil,errors.New("encrypted TARVIS backup requires a password; use an interactive terminal or --password-stdin")
	}
	fmt.Fprint(os.Stderr,"TARVIS backup password (input hidden): ")
	value,err:=term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err!=nil { clearSensitive(value); return nil,fmt.Errorf("read backup password: %w",err) }
	if len(value)==0 || len(value)>4096 { clearSensitive(value); return nil,errors.New("backup password must contain 1-4096 bytes") }
	return value,nil
}

func clearSensitive(value []byte) {
	for index:=range value { value[index]=0 }
}

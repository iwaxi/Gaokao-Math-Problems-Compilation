package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	root := flag.String("root", ".", "repository root")
	address := flag.String("addr", "127.0.0.1:8766", "local listen address")
	open := flag.Bool("open", false, "open the browser after startup")
	flag.Parse()
	if err := run(*root, *address, *open); err != nil {
		log.Fatal(err)
	}
}

func run(root, address string, open bool) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return fmt.Errorf("-addr 必须是 127.0.0.1:<port>")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	layouts, err := NewLayoutStore(filepath.Join(absoluteRoot, "tools", "crop", "manual_image_layout.tex"))
	if err != nil {
		return err
	}
	catalog, err := NewCatalog(absoluteRoot, nil)
	if err != nil {
		return err
	}
	catalog.AttachLayouts(layouts)
	passes, err := NewTrimPassStore(filepath.Join(absoluteRoot, "tools", "crop", "manual_trim_passes.tsv"))
	if err != nil {
		return err
	}
	catalog.AttachTrimPasses(passes)
	if err := catalog.LoadInitial(); err != nil {
		log.Printf("快速目录读取失败，将等待完整检测：%v", err)
	}
	store, err := NewImageStore(absoluteRoot, filepath.Join(absoluteRoot, "tmp", "manual_crop", "history"), layouts)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	catalog.StartRefresh(context.Background())
	url := "http://" + listener.Addr().String() + "/"
	log.Printf("人工裁图前端：%s", url)
	if open {
		go func() {
			time.Sleep(250 * time.Millisecond)
			if err := openBrowser(url); err != nil {
				log.Printf("无法自动打开浏览器：%v", err)
			}
		}()
	}
	return http.Serve(listener, NewServer(NewAPIServer(catalog, store)))
}

func openBrowser(url string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", url)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Start()
}

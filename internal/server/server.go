package server

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"os"

	"github.com/pramudya3/sftp-server/internal/auth"
	"github.com/pramudya3/sftp-server/internal/config"
	"github.com/pramudya3/sftp-server/internal/handler"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Server represents the SFTP server.
type Server struct {
	config *config.Config
	auth   *auth.Authenticator
}

// New creates a new Server instance.
func New(cfg *config.Config, authenticator *auth.Authenticator) *Server {
	return &Server{
		config: cfg,
		auth:   authenticator,
	}
}

// Start starts the SFTP server.
func (s *Server) Start() error {
	sshConfig := &ssh.ServerConfig{
		PasswordCallback: s.passwordCallback,
	}

	signer, err := s.generateOrLoadHostKey()
	if err != nil {
		return fmt.Errorf("host key error: %w", err)
	}
	sshConfig.AddHostKey(signer)

	listener, err := net.Listen("tcp", fmt.Sprintf("%s:%s", s.config.Host, s.config.Port))
	if err != nil {
		return fmt.Errorf("listen error: %w", err)
	}
	log.Printf("SFTP Server listening on %s", listener.Addr())

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Printf("Accept error: %v", err)
			continue
		}
		go s.handleConnection(conn, sshConfig)
	}
}

func (s *Server) passwordCallback(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
	user, err := s.auth.ValidateCredentials(c.User(), string(pass))
	if err != nil {
		return nil, fmt.Errorf("password rejected for %q", c.User())
	}
	return &ssh.Permissions{
		Extensions: map[string]string{
			"prefix": user.Prefix,
		},
	}, nil
}

func (s *Server) handleConnection(nConn net.Conn, sshConfig *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(nConn, sshConfig)
	if err != nil {
		log.Printf("Handshake error: %v", err)
		return
	}
	defer func() {
		conn.Close()
		log.Printf("Connection closed for %s", conn.User())
	}()
	log.Printf("User %s logged in", conn.User())

	go ssh.DiscardRequests(reqs)

	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			newChannel.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			log.Printf("Accept channel error: %v", err)
			continue
		}

		go s.handleSession(channel, requests, conn.Permissions.Extensions["prefix"])
	}
}

func (s *Server) handleSession(channel ssh.Channel, requests <-chan *ssh.Request, prefix string) {
	// Wait for subsystem request
	for req := range requests {
		switch req.Type {
		case "subsystem":
			if string(req.Payload[4:]) == "sftp" {
				req.Reply(true, nil)

				s3Handler, err := handler.NewS3Handler(s.config, prefix)
				if err != nil {
					log.Printf("S3 Init error: %v", err)
					channel.Close()
					return
				}

				svr := sftp.NewRequestServer(channel, sftp.Handlers{
					FileGet:  s3Handler,
					FilePut:  s3Handler,
					FileCmd:  s3Handler,
					FileList: s3Handler,
				})
				if err := svr.Serve(); err == io.EOF {
					svr.Close()
					log.Print("SFTP session closed")
				} else if err != nil {
					log.Printf("SFTP error: %v", err)
				}
				channel.Close()
				return
			}
		}

		// Reject all other requests (shell, pty-req, exec, env, etc.)
		req.Reply(false, nil)
	}
}

func (s *Server) generateOrLoadHostKey() (ssh.Signer, error) {
	keyPath := s.config.HostKeyPath

	keyBytes, err := os.ReadFile(keyPath)
	if err == nil {
		signer, err := ssh.ParsePrivateKey(keyBytes)
		if err == nil {
			return signer, nil
		}
		log.Printf("Error parsing existing key: %v", err)
	}

	// Generate new key
	log.Println("Generating new host key...")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}

	keyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
	if err := os.WriteFile(keyPath, keyPEM, 0600); err != nil {
		log.Printf("Error saving host key: %v", err)
	}

	return ssh.NewSignerFromKey(key)
}

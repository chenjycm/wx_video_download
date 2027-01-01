package interceptor

import (
	"errors"
	"fmt"
	"strconv"

	"wx_channel/internal/buildtags"
	"wx_channel/internal/manager"
	"wx_channel/pkg/certificate"
)

type InterceptorServer struct {
	*manager.HTTPServer
	Interceptor *Interceptor
}

func NewInterceptorServer(settings *InterceptorConfig, cert *certificate.CertFileAndKeyFile) *InterceptorServer {
	interceptor := NewInterceptor(settings, cert)
	addr := settings.ProxyServerHostname + ":" + strconv.Itoa(settings.ProxyServerPort)
	srv := manager.NewHTTPServer("代理服务", "interceptor", addr)
	if buildtags.UsingSunnyNet {
		srv.Disable()
	}
	srv.SetHandler(interceptor)

	return &InterceptorServer{
		HTTPServer:  srv,
		Interceptor: interceptor,
	}
}

func (s *InterceptorServer) Start() error {
	if err := s.Interceptor.Start(); err != nil {
		return fmt.Errorf("failed to start interceptor: %v", err)
	}
	return s.HTTPServer.Start()
}

func (s *InterceptorServer) Stop() error {
	// 先关闭代理设置，防止新流量进入
	interceptor_err := s.Interceptor.Stop()
	if interceptor_err != nil {
		interceptor_err = fmt.Errorf("关闭拦截器失败：%w", interceptor_err)
	}
	server_err := s.HTTPServer.Stop()
	return errors.Join(interceptor_err, server_err)
}

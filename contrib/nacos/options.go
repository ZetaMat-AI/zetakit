package nacos

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

// Option customizes a naming or configuration client. Later values override earlier ones.
type Option func(*options)
type options struct {
	servers                                            []string
	namespace, group, cluster, username, password, dir string
}

// WithServers sets Nacos host:port addresses.
func WithServers(servers ...string) Option {
	list := slices.Clone(servers)
	return func(o *options) { o.servers = list }
}

// WithNamespace selects a Nacos namespace ID.
func WithNamespace(id string) Option { return func(o *options) { o.namespace = id } }

// WithGroup scopes service naming and configuration documents.
func WithGroup(group string) Option { return func(o *options) { o.group = group } }

// WithCluster restricts discovery and registration to the same cluster.
func WithCluster(cluster string) Option { return func(o *options) { o.cluster = cluster } }

// WithCredentials sets credentials supplied by the host application.
func WithCredentials(username, password string) Option {
	return func(o *options) { o.username = username; o.password = password }
}

// WithDirectory chooses a private location for the SDK's logs and cache.
func WithDirectory(dir string) Option { return func(o *options) { o.dir = dir } }

// ValidateServers checks addresses without connecting to the network.
func ValidateServers(addresses []string) error {
	_, err := parseServers(addresses)
	return err
}

const grpcPortOffset = 1000

func parseServers(addresses []string) ([]constant.ServerConfig, error) {
	if len(addresses) == 0 {
		return nil, errors.New("nacos: missing servers")
	}
	var result []constant.ServerConfig
	for _, address := range addresses {
		host, port, err := net.SplitHostPort(address)
		if err != nil || host == "" || strings.ContainsAny(host, " @/?#\t\n") {
			return nil, errors.New("nacos: expected host:port")
		}
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || n > 65535-grpcPortOffset {
			return nil, errors.New("nacos: invalid server port")
		}
		result = append(result, *constant.NewServerConfig(host, n))
	}
	return result, nil
}

func clientParams(opts []Option) (vo.NacosClientParam, options, error) {
	var o options
	for _, opt := range opts {
		if opt == nil {
			return vo.NacosClientParam{}, options{}, errors.New("nacos: nil option")
		}
		opt(&o)
	}
	servers, err := parseServers(o.servers)
	if err != nil {
		return vo.NacosClientParam{}, options{}, err
	}
	if (o.username == "") != (o.password == "") {
		return vo.NacosClientParam{}, options{}, errors.New("nacos: incomplete credentials")
	}
	if o.dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return vo.NacosClientParam{}, options{}, err
		}
		o.dir = filepath.Join(base, "zetakit", "nacos")
	}
	cfg := constant.NewClientConfig(
		constant.WithNamespaceId(o.namespace), constant.WithTimeoutMs(3000),
		constant.WithUsername(o.username), constant.WithPassword(o.password),
		constant.WithNotLoadCacheAtStart(true), constant.WithUpdateCacheWhenEmpty(true),
		constant.WithCacheDir(filepath.Join(o.dir, "cache")), constant.WithLogDir(filepath.Join(o.dir, "logs")), constant.WithLogLevel("warn"),
	)
	return vo.NacosClientParam{ClientConfig: cfg, ServerConfigs: servers}, o, nil
}

package collector

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"github.com/gosnmp/gosnmp"
)

const (
	oidSysDescr  = "1.3.6.1.2.1.1.1.0"
	oidSysUpTime = "1.3.6.1.2.1.1.3.0"
	oidSysName   = "1.3.6.1.2.1.1.5.0"
)

// CheckSNMP polls a network device or NAS via SNMPv1/v2c/v3 without an agent.
func CheckSNMP(ctx context.Context, target config.TargetConfig) CheckResult {
	cfg := target.SNMP
	endpoint := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	res := newResult(target.Name, string(config.TargetSNMP), endpoint, target.Tags)
	timeout := time.Duration(target.TimeoutSeconds) * time.Second

	params, err := buildSNMPClient(cfg, timeout, ctx)
	if err != nil {
		res.Status = StatusDown
		res.Error = err.Error()
		res.Summary = res.Error
		return res
	}

	start := time.Now()
	if err := params.Connect(); err != nil {
		res.LatencyMs = elapsedMs(start)
		res.Status = StatusDown
		res.Error = fmt.Sprintf("snmp connect: %v", err)
		res.Summary = res.Error
		return res
	}
	defer params.Conn.Close()

	oidNames := map[string]string{
		oidSysDescr:  "sys_descr",
		oidSysUpTime: "sys_uptime",
		oidSysName:   "sys_name",
	}
	oids := []string{oidSysDescr, oidSysUpTime, oidSysName}
	for _, custom := range cfg.OIDs {
		oid := strings.TrimPrefix(strings.TrimSpace(custom.OID), ".")
		if oid == "" {
			continue
		}
		if _, exists := oidNames[oid]; !exists {
			oids = append(oids, oid)
		}
		oidNames[oid] = custom.Name
	}

	pkt, err := params.Get(oids)
	res.LatencyMs = elapsedMs(start)
	if err != nil {
		res.Status = StatusDown
		res.Error = fmt.Sprintf("snmp get: %v", err)
		res.Summary = res.Error
		return res
	}

	var sysName string
	var uptimeStr string
	var customSummary []string

	for _, variable := range pkt.Variables {
		oidKey := strings.TrimPrefix(variable.Name, ".")
		friendly := oidNames[oidKey]
		if friendly == "" {
			friendly = oidKey
		}

		switch variable.Type {
		case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView:
			continue
		case gosnmp.OctetString:
			val := strings.TrimSpace(string(variable.Value.([]byte)))
			res.Details[friendly] = val
			if oidKey == oidSysName {
				sysName = val
			}
		case gosnmp.TimeTicks:
			ticks := gosnmp.ToBigInt(variable.Value).Int64()
			sec := float64(ticks) / 100.0
			res.Metrics[friendly+"_sec"] = sec
			if oidKey == oidSysUpTime {
				res.Metrics["uptime_sec"] = sec
				uptimeStr = formatDurationSec(sec)
				res.Details["uptime"] = uptimeStr
			}
		case gosnmp.Integer, gosnmp.Counter32, gosnmp.Gauge32, gosnmp.Counter64, gosnmp.Uinteger32:
			val := float64(gosnmp.ToBigInt(variable.Value).Int64())
			res.Metrics[friendly] = val
			if oidKey != oidSysUpTime {
				customSummary = append(customSummary, fmt.Sprintf("%s=%.0f", friendly, val))
			}
		default:
			res.Details[friendly] = fmt.Sprintf("%v", variable.Value)
		}
	}

	var parts []string
	if sysName != "" {
		parts = append(parts, sysName)
	}
	if uptimeStr != "" {
		parts = append(parts, "up "+uptimeStr)
	}
	parts = append(parts, customSummary...)
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("SNMP v%s OK (%.1fms)", cfg.Version, res.LatencyMs))
	}
	res.Summary = strings.Join(parts, " | ")
	return res
}

func buildSNMPClient(cfg *config.SNMPConfig, timeout time.Duration, ctx context.Context) (*gosnmp.GoSNMP, error) {
	client := &gosnmp.GoSNMP{
		Target:    cfg.Host,
		Port:      uint16(cfg.Port),
		Community: cfg.Community,
		Timeout:   timeout,
		Retries:   1,
		Context:   ctx,
	}

	switch cfg.Version {
	case "1":
		client.Version = gosnmp.Version1
	case "2c", "":
		client.Version = gosnmp.Version2c
	case "3":
		client.Version = gosnmp.Version3
		client.SecurityModel = gosnmp.UserSecurityModel
		v3 := cfg.V3
		if v3 == nil {
			return nil, fmt.Errorf("snmp v3 config missing")
		}
		secLevel := gosnmp.NoAuthNoPriv
		switch strings.ToLower(v3.SecurityLevel) {
		case "authnopriv":
			secLevel = gosnmp.AuthNoPriv
		case "authpriv":
			secLevel = gosnmp.AuthPriv
		}
		client.MsgFlags = secLevel

		authProto := gosnmp.NoAuth
		switch strings.ToUpper(v3.AuthProtocol) {
		case "MD5":
			authProto = gosnmp.MD5
		case "SHA":
			authProto = gosnmp.SHA
		case "SHA256":
			authProto = gosnmp.SHA256
		}

		privProto := gosnmp.NoPriv
		switch strings.ToUpper(v3.PrivProtocol) {
		case "DES":
			privProto = gosnmp.DES
		case "AES":
			privProto = gosnmp.AES
		}

		client.SecurityParameters = &gosnmp.UsmSecurityParameters{
			UserName:                 v3.Username,
			AuthenticationProtocol:   authProto,
			AuthenticationPassphrase: v3.AuthPassword,
			PrivacyProtocol:          privProto,
			PrivacyPassphrase:        v3.PrivPassword,
		}
	default:
		return nil, fmt.Errorf("unsupported snmp version %q", cfg.Version)
	}

	return client, nil
}

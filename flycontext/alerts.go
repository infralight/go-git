package flycontext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/infralight/go-kit/helpers"
	"github.com/infralight/go-kit/maps"
	"github.com/prometheus/client_golang/prometheus"
	"net/http"
	"net/url"

	"time"
)

var (
	taskCompletionTime = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "firefly_task_completion_time",
		Help: "The timestamp of the last completion of a the firefly task, successful or not.",
	})
	taskSuccessTime = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "firefly_task_success_time",
		Help: "The timestamp of the last successful completion of the firefly task time.",
	})
	// TODO: add more metrics for example for number of the success resources fetched, reason, message, severity
)

// AlertSeverity enum for alert severity as string
type AlertSeverity string

const (
	NormalAlertSeverity  AlertSeverity = "normal"
	WarningAlertSeverity AlertSeverity = "warning"
	ErrorAlertSeverity   AlertSeverity = "error"
)

type Alert struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Reason   string `json:"reason"`
}

type AlertOptions struct {
	CustomerReport bool
	ServerURL      string
}

func (ctx *Context) HTTPClient(timeout time.Duration) *Context {
	if ctx.client == nil {
		ctx.client = retryablehttp.NewClient()
		ctx.client.HTTPClient.Timeout = timeout
		ctx.client.CheckRetry = retryablehttp.ErrorPropagatedRetryPolicy
		ctx.client.Logger = nil
	}

	return ctx
}

func (ctx *Context) PrometheusPusher(url, job string) *Context {

	return ctx
}

// AnnotatedAlert annotate alert to given provider.
func (ctx *Context) AnnotatedAlert(opts *AlertOptions, obj interface{}, severity, reason, message string) {
	ctx.AnnotatedAlertf(opts, obj, severity, reason, message)
}

// AnnotatedAlertf annotate alert to given provider.
func (ctx *Context) AnnotatedAlertf(opts *AlertOptions, obj interface{}, severity, reason, messageFmt string, args ...interface{}) {
	if opts == nil {
		return
	}

	result := maps.CreateSafeInterfaceMap()
	if ctx.annotatedData != nil {
		result = ctx.annotatedData
	}

	if ctx.client == nil {
		ctx.HTTPClient(5 * time.Second)
	}

	objMap := helpers.ConvertToMap(obj)
	result.Merge(objMap)

	alert := Alert{
		Severity: severity,
		Message:  fmt.Sprintf(messageFmt, args...),
		Reason:   reason,
	}

	alertMap := helpers.ConvertToMap(alert)
	result.Merge(alertMap)

	// marshal the result alert
	body, err := json.Marshal(result)
	if err != nil {
		ctx.logger.Err(err).Msg("failed to marshal object into json")
		return
	}

	_, err = url.ParseRequestURI(opts.ServerURL)
	if err != nil {
		// avoid retrying rate limited requests
		if res, _ := ctx.client.HTTPClient.Post(opts.ServerURL, "application/json", bytes.NewReader(body)); res != nil &&
			(res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusAccepted) {
			return
		}

		if _, err := ctx.client.Post(opts.ServerURL, "application/json", body); err != nil {
			ctx.logger.Err(err).Msg("unable to send the alert")
			return
		}
	}
}

package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/golang/mock/gomock"
	"github.com/netcracker/qubership-maas/model"
	mock_instance "github.com/netcracker/qubership-maas/service/instance/mock"
	"github.com/stretchr/testify/assert"
)

const (
	lockTestRabbitBody = `{"id": "rabbit-main", "apiUrl": "http://rabbit:15672/api", "amqpUrl": "amqp://rabbit:5672", "user": "u", "password": "p"}`
	lockTestKafkaBody  = `{"id": "kafka-main", "addresses": {"PLAINTEXT": ["kafka:9092"]}, "maasProtocol": "PLAINTEXT",
		"credentials": {"admin": [{"type": "SCRAM", "username": "a", "password": "plain:a"}], "client": [{"type": "SCRAM", "username": "c", "password": "plain:c"}]}}`
)

var operatorOwned = model.InstanceOwnership{CRNamespace: "infra", CRName: "main"}

type restLockCase struct {
	name            string
	operatorEnabled bool
	existing        *model.InstanceOwnership
	wantStatus      int
}

func TestInstanceController_RestLock(t *testing.T) {
	tests := []restLockCase{
		{name: "operator enabled, instance owned by CR", operatorEnabled: true, existing: &operatorOwned, wantStatus: http.StatusConflict},
		{name: "operator enabled, instance not owned", operatorEnabled: true, existing: &model.InstanceOwnership{}, wantStatus: http.StatusOK},
		{name: "operator enabled, instance not found", operatorEnabled: true, existing: nil, wantStatus: http.StatusOK},
		{name: "operator disabled, instance owned by CR", operatorEnabled: false, existing: &operatorOwned, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		for _, op := range []string{"update", "unregister"} {
			t.Run(tt.name+"/rabbit "+op, func(t *testing.T) { assertRabbitRestLock(t, tt, op) })
			t.Run(tt.name+"/kafka "+op, func(t *testing.T) { assertKafkaRestLock(t, tt, op) })
		}
	}
}

func assertRabbitRestLock(t *testing.T, tt restLockCase, op string) {
	rabbit := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
	if tt.operatorEnabled {
		var existing *model.RabbitInstance
		if tt.existing != nil {
			existing = &model.RabbitInstance{Id: "rabbit-main", InstanceOwnership: *tt.existing}
		}
		rabbit.EXPECT().GetById(gomock.Any(), "rabbit-main").Return(existing, nil)
	}
	c := NewInstanceController(nil, rabbit, nil, OperatorSettings{Enabled: tt.operatorEnabled})
	handler, body := c.UpdateRabbitInstance, lockTestRabbitBody
	if op == "unregister" {
		handler, body = c.UnregisterRabbitInstance, `{"id": "rabbit-main"}`
	}
	switch {
	case tt.wantStatus != http.StatusOK:
	case op == "update":
		rabbit.EXPECT().Update(gomock.Any(), gomock.Any()).Return(&model.RabbitInstance{}, nil)
	default:
		rabbit.EXPECT().Unregister(gomock.Any(), "rabbit-main").Return(&model.RabbitInstance{}, nil)
	}
	assertLockResponse(t, handler, body, tt.wantStatus, "rabbit instance `rabbit-main'")
}

func assertKafkaRestLock(t *testing.T, tt restLockCase, op string) {
	kafka := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
	if tt.operatorEnabled {
		var existing *model.KafkaInstance
		if tt.existing != nil {
			existing = &model.KafkaInstance{Id: "kafka-main", InstanceOwnership: *tt.existing}
		}
		kafka.EXPECT().GetById(gomock.Any(), "kafka-main").Return(existing, nil)
	}
	c := NewInstanceController(kafka, nil, nil, OperatorSettings{Enabled: tt.operatorEnabled})
	handler, body := c.UpdateKafkaInstance, lockTestKafkaBody
	if op == "unregister" {
		handler, body = c.UnregisterKafkaInstance, `{"id": "kafka-main"}`
	}
	switch {
	case tt.wantStatus != http.StatusOK:
	case op == "update":
		kafka.EXPECT().Update(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{}, nil)
	default:
		kafka.EXPECT().Unregister(gomock.Any(), "kafka-main").Return(&model.KafkaInstance{}, nil)
	}
	assertLockResponse(t, handler, body, tt.wantStatus, "kafka instance `kafka-main'")
}

func assertLockResponse(t *testing.T, handler fiber.Handler, body string, wantStatus int, instanceRef string) {
	app := fiber.New(fiber.Config{ErrorHandler: TmfErrorHandler})
	app.Post("/instance", handler)

	resp, err := app.Test(httptest.NewRequest("POST", "/instance", strings.NewReader(body)))
	assert.NoError(t, err)
	assert.Equal(t, wantStatus, resp.StatusCode)

	if wantStatus == http.StatusConflict {
		respBody, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(respBody), instanceRef+" is managed by the MaaS operator through CR `main' in namespace `infra'")
		assert.Contains(t, string(respBody), "delete the CR to hand the instance back")
	}
}

func TestInstanceController_SetDefaultLock(t *testing.T) {
	tests := []struct {
		name       string
		operator   OperatorSettings
		wantStatus int
	}{
		{name: "operator enabled, param set", wantStatus: http.StatusConflict,
			operator: OperatorSettings{Enabled: true, DefaultKafkaInstance: "kafka-infra", DefaultRabbitInstance: "rabbit-infra"}},
		{name: "operator enabled, param empty", wantStatus: http.StatusOK,
			operator: OperatorSettings{Enabled: true}},
		{name: "operator disabled, param set", wantStatus: http.StatusOK,
			operator: OperatorSettings{DefaultKafkaInstance: "kafka-infra", DefaultRabbitInstance: "rabbit-infra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Run("rabbit", func(t *testing.T) {
				rabbit := mock_instance.NewMockRabbitInstanceService(gomock.NewController(t))
				if tt.operator.Enabled {
					rabbit.EXPECT().GetById(gomock.Any(), "rabbit-main").Return(&model.RabbitInstance{}, nil).Times(2)
				}
				rabbit.EXPECT().Register(gomock.Any(), gomock.Any()).Return(&model.RabbitInstance{}, nil)
				rabbit.EXPECT().Update(gomock.Any(), gomock.Any()).Return(&model.RabbitInstance{}, nil)
				if tt.wantStatus == http.StatusOK {
					rabbit.EXPECT().SetDefault(gomock.Any(), gomock.Any()).Return(&model.RabbitInstance{}, nil)
					rabbit.EXPECT().Register(gomock.Any(), gomock.Any()).Return(&model.RabbitInstance{}, nil)
					rabbit.EXPECT().Update(gomock.Any(), gomock.Any()).Return(&model.RabbitInstance{}, nil)
				}
				c := NewInstanceController(nil, rabbit, nil, tt.operator)
				message := "default rabbit instance is selected by the DEFAULT_RABBIT_INSTANCE parameter (`rabbit-infra')"
				assertSetDefaultResponse(t, c.SetDefaultRabbitInstance, lockTestRabbitBody, tt.wantStatus, message)
				assertSetDefaultResponse(t, c.RegisterNewRabbitInstance, withExplicitDefault(lockTestRabbitBody), tt.wantStatus, message)
				assertSetDefaultResponse(t, c.UpdateRabbitInstance, withExplicitDefault(lockTestRabbitBody), tt.wantStatus, message)
				assertSetDefaultResponse(t, c.RegisterNewRabbitInstance, lockTestRabbitBody, http.StatusOK, "")
				assertSetDefaultResponse(t, c.UpdateRabbitInstance, lockTestRabbitBody, http.StatusOK, "")
			})

			t.Run("kafka", func(t *testing.T) {
				kafka := mock_instance.NewMockKafkaInstanceService(gomock.NewController(t))
				if tt.operator.Enabled {
					kafka.EXPECT().GetById(gomock.Any(), "kafka-main").Return(&model.KafkaInstance{}, nil).Times(2)
				}
				kafka.EXPECT().Register(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{}, nil)
				kafka.EXPECT().Update(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{}, nil)
				if tt.wantStatus == http.StatusOK {
					kafka.EXPECT().SetDefault(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{}, nil)
					kafka.EXPECT().Register(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{}, nil)
					kafka.EXPECT().Update(gomock.Any(), gomock.Any()).Return(&model.KafkaInstance{}, nil)
				}
				c := NewInstanceController(kafka, nil, nil, tt.operator)
				message := "default kafka instance is selected by the DEFAULT_KAFKA_INSTANCE parameter (`kafka-infra')"
				assertSetDefaultResponse(t, c.SetDefaultKafkaInstance, lockTestKafkaBody, tt.wantStatus, message)
				assertSetDefaultResponse(t, c.RegisterNewKafkaInstance, withExplicitDefault(lockTestKafkaBody), tt.wantStatus, message)
				assertSetDefaultResponse(t, c.UpdateKafkaInstance, withExplicitDefault(lockTestKafkaBody), tt.wantStatus, message)
				assertSetDefaultResponse(t, c.RegisterNewKafkaInstance, lockTestKafkaBody, http.StatusOK, "")
				assertSetDefaultResponse(t, c.UpdateKafkaInstance, lockTestKafkaBody, http.StatusOK, "")
			})
		})
	}
}

func withExplicitDefault(body string) string {
	return strings.TrimSuffix(body, "}") + `,"default":true}`
}

func assertSetDefaultResponse(t *testing.T, handler fiber.Handler, body string, wantStatus int, wantMessage string) {
	app := fiber.New(fiber.Config{ErrorHandler: TmfErrorHandler})
	app.Put("/instance/default", handler)

	resp, err := app.Test(httptest.NewRequest("PUT", "/instance/default", strings.NewReader(body)))
	assert.NoError(t, err)
	assert.Equal(t, wantStatus, resp.StatusCode)

	if wantStatus == http.StatusConflict {
		respBody, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(respBody), wantMessage)
	}
}

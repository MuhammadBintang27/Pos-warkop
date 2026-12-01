package controllers

import (
	"bytes"
	"encoding/json"
	"strconv"

	"warkop/internal/dto"
	"warkop/internal/middleware"
	"warkop/internal/services"
	"warkop/internal/utils"

	"github.com/gofiber/fiber/v2"
)

// SinkronController: cloud memakai Daftar/Salin/Master/Dorong/Alamat, server lokal memakai Status/DaftarLokal.
type SinkronController struct {
	cloud *services.SinkronCloud
	lokal *services.SinkronLokal
}

func NewSinkronController(cloud *services.SinkronCloud, lokal *services.SinkronLokal) *SinkronController {
	return &SinkronController{cloud: cloud, lokal: lokal}
}

func (h *SinkronController) Daftar(c *fiber.Ctx) error {
	var req dto.LoginRequest
	if err := middleware.ParseAndValidate(c, &req); err != nil {
		return err
	}
	res, err := h.cloud.Daftar(req)
	if err != nil {
		return handleErr(c, err, "Daftar sinkron error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "PC kasir terdaftar", res)
}

func (h *SinkronController) Salin(c *fiber.Ctx) error {
	res, err := h.cloud.Salin(middleware.StasiunKlien(c))
	if err != nil {
		return handleErr(c, err, "Salin sinkron error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "Data usaha", res)
}

func (h *SinkronController) Master(c *fiber.Ctx) error {
	versi, _ := strconv.ParseInt(c.Query("versi"), 10, 64)
	res, err := h.cloud.Master(middleware.StasiunKlien(c), versi)
	if err != nil {
		return handleErr(c, err, "Master sinkron error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "Data master", res)
}

func (h *SinkronController) Dorong(c *fiber.Ctx) error {
	var req dto.SinkronDorong
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.UseNumber() // angka tetap utuh sampai ditulis ke MySQL
	if err := dec.Decode(&req); err != nil {
		return utils.SendError(c, fiber.StatusBadRequest, "Data sinkron tidak valid")
	}
	if err := h.cloud.Dorong(middleware.StasiunKlien(c), req); err != nil {
		return handleErr(c, err, "Dorong sinkron error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "Diterima")
}

func (h *SinkronController) Alamat(c *fiber.Ctx) error {
	res, err := h.cloud.Alamat(kid(c))
	if err != nil {
		return handleErr(c, err, "Alamat lokal error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "Alamat server lokal", res)
}

func (h *SinkronController) Status(c *fiber.Ctx) error {
	res, err := h.lokal.Status(c.Query("lengkap") == "1")
	if err != nil {
		return handleErr(c, err, "Status lokal error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "Status server lokal", res)
}

func (h *SinkronController) DaftarLokal(c *fiber.Ctx) error {
	var req dto.LoginRequest
	if err := middleware.ParseAndValidate(c, &req); err != nil {
		return err
	}
	if err := h.lokal.Daftar(req); err != nil {
		return handleErr(c, err, "Daftar lokal error")
	}
	return utils.SendSuccess(c, fiber.StatusOK, "PC kasir terdaftar dan data usaha sudah disalin")
}

// Copyright (C) 2019 oVirt Maintainers
// All rights reserved.
//
// This software may be modified and distributed under the terms
// of the BSD-2 license.  See the LICENSE file for details.

package ovirt

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ovirtsdk4 "github.com/ovirt/go-ovirt/v4"
)

const BufferSize = 50 * 1048576 // 50MiB

func resourceOvirtImageTransfer(c *providerContext) *schema.Resource {
	return &schema.Resource{
		CreateWithoutTimeout: withContext(c.resourceOvirtImageTransferCreate),
		Read:                 resourceOvirtImageTransferRead,
		DeleteWithoutTimeout: withContext(resourceOvirtImageTransferDelete),
		Importer: &schema.ResourceImporter{
			State: schema.ImportStatePassthrough,
		},

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Update: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(10 * time.Minute),
		},

		Schema: map[string]*schema.Schema{
			// the name of the uploaded image
			"alias": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"source_url": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"storage_domain_id": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
				ForceNew: true,
			},
			"sparse": {
				Type:     schema.TypeBool,
				Optional: true,
				ForceNew: true,
			},
			"disk_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}

func (c *providerContext) resourceOvirtImageTransferCreate(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)

	alias := d.Get("alias").(string)
	domainID := d.Get("storage_domain_id").(string)
	correlationID := fmt.Sprintf("image_transfer_%s", alias)

	image, err := openSourceImage(ctx, d.Get("source_url").(string))
	if err != nil {
		return fmt.Errorf("failed preparing the image for transfer: %w", err)
	}
	defer image.Close()

	disk, err := ovirtsdk4.NewDiskBuilder().
		Alias(alias).
		Description(d.Get("description").(string)).
		Format(image.format).
		ProvisionedSize(image.virtualSize).
		InitialSize(image.virtualSize).
		StorageDomainsOfAny(
			ovirtsdk4.NewStorageDomainBuilder().
				Id(domainID).
				MustBuild()).
		Sparse(d.Get("sparse").(bool)).
		Build()
	if err != nil {
		return err
	}

	addResp, err := conn.SystemService().DisksService().Add().Disk(disk).
		Query("correlation_id", correlationID).
		Send()
	if err != nil {
		return fmt.Errorf("failed to create the disk %s: %w", alias, err)
	}
	// From now on a failure leaves a tainted resource, so the disk is not lost.
	d.SetId(addResp.MustDisk().MustId())

	if err := waitForDiskOK(ctx, conn, d.Id(), d.Timeout(schema.TimeoutCreate)); err != nil {
		return err
	}

	log.Printf("[DEBUG] Starting a transfer for disk %s", d.Id())
	if err := c.uploadToDisk(ctx, conn, image, d.Id(), correlationID, d.Timeout(schema.TimeoutCreate)); err != nil {
		return err
	}

	jobFinishedConf := &retry.StateChangeConf{
		// An empty list indicates all jobs are completed
		Target:     []string{},
		Refresh:    jobRefreshFunc(conn, correlationID),
		Timeout:    d.Timeout(schema.TimeoutCreate),
		Delay:      10 * time.Second,
		MinTimeout: 15 * time.Second,
	}
	if _, err := jobFinishedConf.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("failed to wait for the jobs of the upload to disk %s: %w", d.Id(), err)
	}
	if err := waitForDiskOK(ctx, conn, d.Id(), d.Timeout(schema.TimeoutCreate)); err != nil {
		return err
	}

	return resourceOvirtImageTransferRead(d, meta)
}

// waitForDiskOK waits until the disk is usable. The engine removes the disk of a
// failed upload, which is an error as well.
func waitForDiskOK(ctx context.Context, conn *ovirtsdk4.Connection, diskID string, timeout time.Duration) error {
	stateConf := &retry.StateChangeConf{
		Pending:    []string{string(ovirtsdk4.DISKSTATUS_LOCKED)},
		Target:     []string{string(ovirtsdk4.DISKSTATUS_OK)},
		Refresh:    DiskStateRefreshFunc(conn, diskID),
		Timeout:    timeout,
		MinTimeout: 3 * time.Second,
	}
	if _, err := stateConf.WaitForStateContext(ctx); err != nil {
		return fmt.Errorf("failed to wait for disk %s to become OK: %w", diskID, err)
	}
	return nil
}

// uploadToDisk uploads the image to the disk and finishes the transfer. If the
// upload fails, the transfer is canceled.
func (c *providerContext) uploadToDisk(ctx context.Context, conn *ovirtsdk4.Connection, image *sourceImage, diskID, correlationID string, timeout time.Duration) error {
	transfersService := conn.SystemService().ImageTransfersService()
	addResp, err := transfersService.Add().
		ImageTransfer(ovirtsdk4.NewImageTransferBuilder().
			Image(ovirtsdk4.NewImageBuilder().Id(diskID).MustBuild()).
			MustBuild()).
		Query("correlation_id", correlationID).
		Send()
	if err != nil {
		return fmt.Errorf("failed to start an image transfer for disk %s: %w", diskID, err)
	}
	transferID := addResp.MustImageTransfer().MustId()
	transferService := transfersService.ImageTransferService(transferID)

	err = func() error {
		transferringConf := &retry.StateChangeConf{
			Pending:    []string{string(ovirtsdk4.IMAGETRANSFERPHASE_INITIALIZING)},
			Target:     []string{string(ovirtsdk4.IMAGETRANSFERPHASE_TRANSFERRING)},
			Refresh:    ImageTransferStateRefreshFunc(conn, transferID),
			Timeout:    timeout,
			MinTimeout: 3 * time.Second,
		}
		transfer, err := transferringConf.WaitForStateContext(ctx)
		if err != nil {
			return fmt.Errorf("failed to wait for the start of image transfer %s: %w", transferID, err)
		}
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: c.tlsConfig}}
		defer client.CloseIdleConnections()
		uploadURL, err := detectUploadURL(ctx, client, transfer.(*ovirtsdk4.ImageTransfer))
		if err != nil {
			return err
		}
		return putImage(ctx, client, uploadURL, image)
	}()

	if err != nil {
		log.Printf("[WARN] Upload to disk %s failed, canceling the image transfer: %s", diskID, err)
		// The transfer has to be canceled after an interruption as well, but the
		// user does not wait for long then.
		if ctx.Err() != nil {
			timeout = min(timeout, time.Minute)
		}
		cancelCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer stop()
		cancelImageTransfer(cancelCtx, transferService, correlationID)
		return err
	}
	ctx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	return finalizeImageTransfer(ctx, conn, transferService, diskID)
}

func putImage(ctx context.Context, client *http.Client, uploadURL string, image *sourceImage) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bufio.NewReaderSize(image.file, BufferSize))
	if err != nil {
		return err
	}
	request.Header.Add("content-type", "application/octet-stream")
	request.ContentLength = image.size
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("failed to upload the image: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil {
		return fmt.Errorf("failed to read the response of ovirt-imageio: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("ovirt-imageio refused the image: %s: %s", response.Status, body)
	}
	return nil
}

func finalizeImageTransfer(
	ctx context.Context,
	conn *ovirtsdk4.Connection,
	transferService *ovirtsdk4.ImageTransferService,
	diskID string,
) error {
	if _, err := transferService.Finalize().Send(); err != nil {
		return fmt.Errorf("failed to finalize image transfer (%w)", err)
	}
	var notFoundError *ovirtsdk4.NotFoundError
	if err := waitForImageTransferState(
		ctx,
		transferService,
		ovirtsdk4.IMAGETRANSFERPHASE_FINISHED_SUCCESS,
		[]ovirtsdk4.ImageTransferPhase{
			ovirtsdk4.IMAGETRANSFERPHASE_FINISHED_FAILURE,
			ovirtsdk4.IMAGETRANSFERPHASE_PAUSED_SYSTEM,
		},
	); err != nil {
		// If it's a not found error we fall back to checking the disk status below. This is used for <4.4.7
		// where the transfer is removed immediately after finalizing.
		if !errors.As(err, &notFoundError) {
			return err
		}
	}
	for {
		log.Printf("Waiting for disk to become OK...")
		select {
		case <-ctx.Done():
			return fmt.Errorf("stopped waiting for disk %s to become OK: %w", diskID, ctx.Err())
		case <-time.After(time.Second * 5):
		}
		req, err := conn.SystemService().DisksService().DiskService(diskID).Get().Send()
		if err != nil {
			if errors.As(err, &notFoundError) {
				return fmt.Errorf("upload failed, disk %s removed (%v)", diskID, err)
			}
			log.Printf("failed to fetch disk %s (%v)", diskID, err)
			continue
		}
		switch req.MustDisk().MustStatus() {
		case ovirtsdk4.DISKSTATUS_OK:
			return nil
		case ovirtsdk4.DISKSTATUS_ILLEGAL:
			return fmt.Errorf("upload failed, disk is in %s status", req.MustDisk().MustStatus())
		}
	}
}

func cancelImageTransfer(
	ctx context.Context,
	transferService *ovirtsdk4.ImageTransferService,
	correlationID string,
) {
	if _, e2 := transferService.Cancel().Query("correlation_id", correlationID).Send(); e2 != nil {
		log.Printf("failed to cancel image upload (%v)", e2)
		return
	}
	if e2 := waitForImageTransferState(
		ctx,
		transferService,
		ovirtsdk4.IMAGETRANSFERPHASE_FINISHED_FAILURE,
		[]ovirtsdk4.ImageTransferPhase{
			ovirtsdk4.IMAGETRANSFERPHASE_FINISHED_SUCCESS,
			ovirtsdk4.IMAGETRANSFERPHASE_PAUSED_SYSTEM,
		},
	); e2 != nil {
		log.Printf("failed to wait for canceled image upload to enter failure state (%v)", e2)
	}
}

func waitForImageTransferState(
	ctx context.Context,
	transferService *ovirtsdk4.ImageTransferService,
	waitForPhase ovirtsdk4.ImageTransferPhase,
	disallowedPhases []ovirtsdk4.ImageTransferPhase,
) error {
	log.Printf("Waiting for image transfer to enter %s state...", waitForPhase)
	var notFoundError *ovirtsdk4.NotFoundError
	for {
		log.Printf("Waiting for image transfer to enter finished state...")
		select {
		case <-ctx.Done():
			return fmt.Errorf("stopped waiting for the image transfer to enter %s: %w", waitForPhase, ctx.Err())
		case <-time.After(time.Second * 5):
		}
		req, err := transferService.Get().Send()
		if err != nil {
			if errors.As(err, &notFoundError) {
				// Return the error directly and let the calling party deal with it.
				// This is the case on <4.4.7, where the transfer is removed immediately.
				return err
			} else {
				log.Printf("Error while fetching image transfer (%v)", err)
				continue
			}
		}
		imageTransfer, ok := req.ImageTransfer()
		if !ok {
			return fmt.Errorf("image transfer no longer exists (possibly deleted by engine?) (%v)", err)
		}

		log.Printf("Image transfer is in %s state.", req.MustImageTransfer().MustPhase())
		if imageTransfer.MustPhase() == waitForPhase {
			log.Printf("Image transfer finished.")
			break
		}
		for _, phase := range disallowedPhases {
			if req.MustImageTransfer().MustPhase() == phase {
				return fmt.Errorf(
					"image transfer is in an incorrect state: %s",
					req.MustImageTransfer().MustPhase(),
				)
			}
		}
	}
	return nil
}

// detectUploadURL finds the endpoint of ovirt-imageio that answers: the one on the
// host if it is reachable, otherwise the proxy on the engine.
func detectUploadURL(ctx context.Context, client *http.Client, transfer *ovirtsdk4.ImageTransfer) (string, error) {
	probe := *client
	probe.Timeout = 30 * time.Second

	var urls []string
	if hostURL, ok := transfer.TransferUrl(); ok && hostURL != "" {
		urls = append(urls, hostURL)
	}
	if proxyURL, ok := transfer.ProxyUrl(); ok && proxyURL != "" {
		urls = append(urls, proxyURL)
	}
	var failures []error
	for _, u := range urls {
		err := func() error {
			request, err := http.NewRequestWithContext(ctx, http.MethodOptions, u, nil)
			if err != nil {
				return err
			}
			response, err := probe.Do(request)
			if err != nil {
				return err
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK {
				return fmt.Errorf("OPTIONS %s: %s", request.URL.Host, response.Status)
			}
			return nil
		}()
		if err == nil {
			return u, nil
		}
		log.Printf("[DEBUG] ovirt-imageio is not available: %s", err)
		failures = append(failures, err)
	}
	return "", fmt.Errorf("no endpoint of ovirt-imageio is available: %w", errors.Join(failures...))
}

func resourceOvirtImageTransferRead(d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	getDiskResp, err := conn.SystemService().DisksService().
		DiskService(d.Id()).Get().Send()
	if err != nil {
		if isNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}

	disk, ok := getDiskResp.Disk()
	if !ok {
		d.SetId("")
		return nil
	}
	d.Set("disk_id", disk.MustId())

	if sds, ok := disk.StorageDomains(); ok {
		if len(sds.Slice()) > 0 {
			d.Set("storage_domain_id", sds.Slice()[0].MustId())
		}
	}
	if alias, ok := disk.Alias(); ok {
		d.Set("alias", alias)
	}
	if sparse, ok := disk.Sparse(); ok {
		d.Set("sparse", sparse)
	}

	return nil
}

func resourceOvirtImageTransferDelete(ctx context.Context, d *schema.ResourceData, meta interface{}) error {
	conn := meta.(*ovirtsdk4.Connection)
	diskService := conn.SystemService().
		DisksService().
		DiskService(d.Id())

	return retry.RetryContext(ctx, 2*time.Minute, func() *retry.RetryError {
		log.Printf("[DEBUG] Now to remove Disk (%s)", d.Id())
		_, e := diskService.Remove().Send()
		if e != nil {
			if _, ok := e.(*ovirtsdk4.NotFoundError); ok {
				log.Printf("[DEBUG] Disk (%s) has been removed", d.Id())
				return nil
			}
			return retry.RetryableError(fmt.Errorf("Error removing Disk (%s): %s", d.Id(), e))
		}
		return retry.RetryableError(fmt.Errorf("Disk (%s) is still being removed", d.Id()))
	})
}

// ImageTransferStateRefreshFunc returns a retry.StateRefreshFunc that is used to watch
// an oVirt image transfer.
func ImageTransferStateRefreshFunc(conn *ovirtsdk4.Connection, transferId string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		r, err := conn.SystemService().
			ImageTransfersService().
			ImageTransferService(transferId).
			Get().
			Send()
		if err != nil {
			if _, ok := err.(*ovirtsdk4.NotFoundError); ok {
				// should occur only if the transfer was deleted
				return nil, "", nil
			}
			return nil, "", err
		}

		return r.MustImageTransfer(), string(r.MustImageTransfer().MustPhase()), nil
	}
}

// sourceImage is a local file with the image to upload.
type sourceImage struct {
	file *os.File
	// temporary files are removed on Close
	temporary bool
	size      int64
	// virtualSize is the size of the disk for a guest
	virtualSize int64
	format      ovirtsdk4.DiskFormat
}

func (i *sourceImage) Close() {
	i.file.Close()
	if i.temporary {
		if err := os.Remove(i.file.Name()); err != nil {
			log.Printf("[WARN] Failed to remove the downloaded image: %s", err)
		}
	}
}

// openSourceImage opens a local image, given as a path or a file:// URL, or
// downloads a remote one.
func openSourceImage(ctx context.Context, source string) (image *sourceImage, err error) {
	image = &sourceImage{}
	switch {
	case strings.HasPrefix(source, "file://"):
		u, err := url.Parse(source)
		if err != nil {
			return nil, err
		}
		image.file, err = os.Open(u.Path)
		if err != nil {
			return nil, err
		}
	case strings.HasPrefix(source, "/"):
		if image.file, err = os.Open(source); err != nil {
			return nil, err
		}
	default:
		if image.file, err = downloadImage(ctx, source); err != nil {
			return nil, err
		}
		image.temporary = true
	}
	if err := image.inspect(); err != nil {
		image.Close()
		return nil, err
	}
	return image, nil
}

func downloadImage(ctx context.Context, source string) (*os.File, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", source, resp.Status)
	}
	file, err := os.CreateTemp("", "*-ovirt-image.downloaded")
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(file, resp.Body); err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, fmt.Errorf("failed to download %s: %w", source, err)
	}
	return file, nil
}

// inspect detects the format and the sizes and rewinds the file.
func (i *sourceImage) inspect() error {
	info, err := i.file.Stat()
	if err != nil {
		return err
	}
	i.size = info.Size()
	if i.size == 0 {
		return errors.New("the image is empty")
	}
	header := make([]byte, qcowHeaderSize)
	n, err := i.file.ReadAt(header, 0)
	if err != nil && err != io.EOF {
		return err
	}
	if virtualSize, ok := parseQcowSize(header[:n]); ok {
		i.format = ovirtsdk4.DISKFORMAT_COW
		i.virtualSize = virtualSize
	} else {
		i.format = ovirtsdk4.DISKFORMAT_RAW
		// a disk consists of whole sectors
		i.virtualSize = (i.size + sectorSize - 1) / sectorSize * sectorSize
	}
	_, err = i.file.Seek(0, io.SeekStart)
	return err
}

const (
	qcowHeaderSize = 32
	sectorSize     = 512
)

// parseQcowSize returns the virtual size from the header of a QCOW image.
func parseQcowSize(header []byte) (int64, bool) {
	if len(header) < qcowHeaderSize || string(header[0:4]) != "QFI\xfb" {
		return 0, false
	}
	return int64(binary.BigEndian.Uint64(header[24:32])), true
}

func jobRefreshFunc(conn *ovirtsdk4.Connection, correlationID string) retry.StateRefreshFunc {
	return func() (interface{}, string, error) {
		jobResp, err := conn.SystemService().JobsService().List().Search(fmt.Sprintf("correlation_id=%s", correlationID)).Send()
		if err != nil {
			return nil, "", err
		}
		if jobSlice, ok := jobResp.Jobs(); ok && len(jobSlice.Slice()) > 0 {
			jobs := jobSlice.Slice()
			for _, job := range jobs {
				if status, _ := job.Status(); status == ovirtsdk4.JOBSTATUS_STARTED {
					return job, string(job.MustId()), nil
				}
			}
		}

		return nil, "", nil
	}
}
